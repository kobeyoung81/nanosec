# A Playwright MCP server for the agents of this host.
#
# Only two things live here: the MCP server and the Chromium it drives.
# A person no longer watches this browser (no Xvfb, no VNC), and nothing sits in
# front of it (no nginx): the host is internal, the port carries no login, and
# the only callers are agents on the same network.
#
# Sessions are isolated: `--isolated` keeps each client's profile in memory, so
# two agents never share a page or a cookie. Logins are per session — the app's
# own API issues a token (`POST /api/auth/v1/token`), so nothing needs to be
# persisted to disk.
FROM mcr.microsoft.com/playwright:v1.65.2-jammy

ENV PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1 \
    MCP_PORT=8931

# Pinned: the MCP server and the browser image must not drift apart on a rebuild.
RUN npm install --global --no-audit --no-fund @playwright/mcp@0.0.86 \
 && npm cache clean --force

COPY entrypoint.sh /usr/local/bin/entrypoint.sh
RUN chmod 0755 /usr/local/bin/entrypoint.sh

EXPOSE 8931

# The MCP server speaks HTTP only after a client opens an SSE stream, so a GET is
# not a health check. Opening the TCP connection is: it proves the listener is up
# without pretending to speak the protocol.
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 \
  CMD bash -c 'exec 3<>/dev/tcp/127.0.0.1/8931' || exit 1

ENTRYPOINT ["/usr/local/bin/entrypoint.sh"]
