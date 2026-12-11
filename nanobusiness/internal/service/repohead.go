package service

// The gate report names a commit; proving it means asking the repository what
// the branch head is. That is a network call with three failure modes that must
// stay distinct: the ref moved (stale), the ref is gone (merged), and we cannot
// tell (block). A resolver that collapses them into one ok bool would turn a
// timeout into a pass.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
)

// HeadResult is one ref's head. Exists=false means the ref is not there, which
// is not an error: a squash merge deletes the task branch.
type HeadResult struct {
	SHA    string
	Exists bool
}

// HeadResolver resolves a branch head and a pull request head. Both are network
// calls: an implementation must time out and must be safe for concurrent use.
type HeadResolver interface {
	// Head resolves ref as refs/heads/<ref>, or as-is when it starts with refs/.
	Head(ctx context.Context, repoURL, ref string) (HeadResult, error)
	// PRHead resolves refs/pull/<n>/head, then refs/merge-requests/<n>/head.
	PRHead(ctx context.Context, repoURL string, number int) (HeadResult, error)
}

// ErrHeadUnknown is the "cannot tell" error. Callers turn it into
// gate_report_head_unknown and block; it never means "no problem".
var ErrHeadUnknown = errors.New("cannot resolve the branch head")

const (
	headTimeout  = 3 * time.Second
	headCacheTTL = 30 * time.Second
)

type headEntry struct {
	res HeadResult
	at  time.Time
}

type gitHeads struct {
	home string
	// execFn replaces the git process in tests; nil runs git.
	execFn func(ctx context.Context, repoURL string, refspecs []string) (map[string]string, error)

	mu    sync.Mutex
	cache map[string]headEntry
	// busy holds one mutex per exec key, so concurrent judgements of the same
	// ref share a single git call while different refs stay independent.
	busy map[string]*sync.Mutex
}

// NewGitHeads is the production resolver: git ls-remote, no credentials, one
// exec per distinct key per 30s, at most one exec per key in flight.
func NewGitHeads() HeadResolver {
	g := &gitHeads{cache: map[string]headEntry{}, busy: map[string]*sync.Mutex{}}
	if home, err := os.MkdirTemp("", "nanobusiness-git-home-"); err == nil {
		g.home = home
	} else {
		slog.Warn("gate: cannot create a private git home, git will use the process one", "error", err)
	}
	return g
}

// GitAvailable is the startup self-check. A missing git only warns: gate
// reports then block, which is the designed failure direction.
func GitAvailable() bool {
	ctx, cancel := context.WithTimeout(context.Background(), headTimeout)
	defer cancel()
	return exec.CommandContext(ctx, "git", "--version").Run() == nil
}

func (g *gitHeads) Head(ctx context.Context, repoURL, ref string) (HeadResult, error) {
	refspec := ref
	if !strings.HasPrefix(refspec, "refs/") {
		refspec = "refs/heads/" + refspec
	}
	found, err := g.resolve(ctx, repoURL, []string{refspec})
	if err != nil {
		return HeadResult{}, err
	}
	if sha, ok := found[refspec]; ok {
		return HeadResult{SHA: sha, Exists: true}, nil
	}
	return HeadResult{Exists: false}, nil
}

func (g *gitHeads) PRHead(ctx context.Context, repoURL string, number int) (HeadResult, error) {
	refspecs := []string{
		fmt.Sprintf("refs/pull/%d/head", number),
		fmt.Sprintf("refs/merge-requests/%d/head", number),
	}
	found, err := g.resolve(ctx, repoURL, refspecs)
	if err != nil {
		return HeadResult{}, err
	}
	for _, refspec := range refspecs {
		if sha, ok := found[refspec]; ok {
			return HeadResult{SHA: sha, Exists: true}, nil
		}
	}
	return HeadResult{Exists: false}, nil
}

// resolve answers each refspec from the cache when it can, and runs one
// ls-remote for the rest. A successful "not there" is cached; an error is not,
// so a network blip cannot pin a ref to unknown for 30 seconds.
func (g *gitHeads) resolve(ctx context.Context, repoURL string, refspecs []string) (map[string]string, error) {
	now := time.Now()
	found := map[string]string{}
	var missing []string
	g.mu.Lock()
	for _, refspec := range refspecs {
		entry, ok := g.cache[repoURL+"\x00"+refspec]
		if ok && now.Sub(entry.at) < headCacheTTL {
			if entry.res.Exists {
				found[refspec] = entry.res.SHA
			}
			continue
		}
		missing = append(missing, refspec)
	}
	g.mu.Unlock()
	if len(missing) == 0 {
		return found, nil
	}

	key := repoURL + "\x00" + strings.Join(missing, "\x00")
	g.mu.Lock()
	flight, ok := g.busy[key]
	if !ok {
		flight = &sync.Mutex{}
		g.busy[key] = flight
	}
	g.mu.Unlock()
	flight.Lock()
	defer flight.Unlock()

	// Another caller may have filled the cache while this one waited.
	var still []string
	g.mu.Lock()
	for _, refspec := range missing {
		entry, ok := g.cache[repoURL+"\x00"+refspec]
		if ok && time.Since(entry.at) < headCacheTTL {
			if entry.res.Exists {
				found[refspec] = entry.res.SHA
			}
			continue
		}
		still = append(still, refspec)
	}
	g.mu.Unlock()
	if len(still) == 0 {
		return found, nil
	}

	execFn := g.execFn
	if execFn == nil {
		execFn = g.lsRemote
	}
	heads, err := execFn(ctx, repoURL, still)
	if err != nil {
		return nil, err
	}
	at := time.Now()
	g.mu.Lock()
	for _, refspec := range still {
		sha, ok := heads[refspec]
		entry := headEntry{res: HeadResult{SHA: sha, Exists: ok}, at: at}
		g.cache[repoURL+"\x00"+refspec] = entry
		if ok {
			found[refspec] = sha
		}
	}
	g.mu.Unlock()
	return found, nil
}

func (g *gitHeads) lsRemote(ctx context.Context, repoURL string, refspecs []string) (map[string]string, error) {
	cctx, cancel := context.WithTimeout(ctx, headTimeout)
	defer cancel()

	args := append([]string{"-c", "credential.helper=", "ls-remote", "--refs", repoURL}, refspecs...)
	cmd := exec.CommandContext(cctx, "git", args...)
	// A private home and no terminal prompt: git must fail, not wait on a
	// credential prompt that nothing will answer.
	env := []string{
		"PATH=" + os.Getenv("PATH"),
		"GIT_TERMINAL_PROMPT=0",
		"GIT_ASKPASS=/bin/true",
		"GIT_CONFIG_NOSYSTEM=1",
		"LC_ALL=C",
	}
	if g.home != "" {
		env = append(env, "HOME="+g.home)
	}
	cmd.Env = env
	cmd.WaitDelay = headTimeout
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		detail := scrubCredentials(stderr.String())
		if len(detail) > 200 {
			detail = detail[:200]
		}
		return nil, fmt.Errorf("%w: %v %s", ErrHeadUnknown, err, detail)
	}
	heads := map[string]string{}
	want := map[string]bool{}
	for _, refspec := range refspecs {
		want[refspec] = true
	}
	for _, line := range strings.Split(string(out), "\n") {
		sha, ref, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if !ok || !want[ref] {
			continue
		}
		if len(sha) == 40 {
			heads[ref] = sha
		}
	}
	return heads, nil
}

// credentialRE matches the userinfo part of a URL, which must not reach a log
// line or an API error.
var credentialRE = regexp.MustCompile(`://[^/@\s]+@`)

func scrubCredentials(s string) string {
	return credentialRE.ReplaceAllString(s, "://***@")
}
