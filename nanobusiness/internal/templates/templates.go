// Package templates ships the lab business units: four small, linear definitions
// that cover the participant patterns a reader can install with one click.
//
// They live in the binary, not in the database, so a fresh organisation has
// something to install without an upload and without a network call. Every file
// is validated by the same seventeen checks an imported document goes through
// (see templates_test.go): a template that cannot be enabled must not be
// offered.
package templates

import (
	"embed"
	"encoding/json"
	"fmt"
	"sort"
)

//go:embed catalog.json *.bu.json
var files embed.FS

// Template is one catalog entry. File is the embedded document's name.
type Template struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Pattern      string   `json:"pattern"`
	Steps        int      `json:"steps"`
	Maturity     string   `json:"maturity"`
	File         string   `json:"file"`
	Summary      string   `json:"summary"`
	Participants []string `json:"participants"`
}

type catalog struct {
	Templates []Template `json:"templates"`
}

// Catalog returns every template, ordered by id so two calls agree.
func Catalog() ([]Template, error) {
	raw, err := files.ReadFile("catalog.json")
	if err != nil {
		return nil, err
	}
	var c catalog
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, fmt.Errorf("catalog.json: %w", err)
	}
	for i := range c.Templates {
		if c.Templates[i].ID == "" || c.Templates[i].File == "" {
			return nil, fmt.Errorf("catalog entry %d has no id or file", i)
		}
	}
	sort.Slice(c.Templates, func(i, j int) bool { return c.Templates[i].ID < c.Templates[j].ID })
	return c.Templates, nil
}

// Get reads one template's document.
func Get(id string) (Template, []byte, error) {
	rows, err := Catalog()
	if err != nil {
		return Template{}, nil, err
	}
	for _, t := range rows {
		if t.ID != id {
			continue
		}
		raw, err := files.ReadFile(t.File)
		if err != nil {
			return Template{}, nil, err
		}
		return t, raw, nil
	}
	return Template{}, nil, fmt.Errorf("template %q not found", id)
}
