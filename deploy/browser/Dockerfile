# A headed Chromium that people can watch (noVNC) and agents can drive (MCP).
#
# The official Playwright image ships Chromium and Node but only supports a
# headless browser, so the display server and the VNC bridge are added here and
# `entrypoint.sh` wires them together.
FROM mcr.microsoft.com/playwright:v1.65.2-jammy

ENV DEBIAN_FRONTEND=noninteractive \
    DISPLAY=:99 \
    PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1 \
    MCP_PORT=8932

# xvfb: the screen Chromium draws on; x11vnc + novnc/websockify: the browser view
# a person opens; nginx: the token check in front of the MCP port; gettext-base:
# envsubst for the nginx template.
RUN apt-get update \
 && apt-get install -y --no-install-recommends \
      xvfb x11vnc novnc websockify nginx gettext-base curl ca-certificates \
 && rm -rf /var/lib/apt/lists/*

# Pinned: the MCP server and the browser image must not drift apart on a rebuild.
RUN npm install -g @playwright/mcp@0.0.86 \
 && npm cache clean --force

COPY nginx.conf.template /etc/nginx/browser.conf.template
COPY entrypoint.sh /usr/local/bin/entrypoint.sh
RUN chmod 0755 /usr/local/bin/entrypoint.sh

EXPOSE 8931 6080

HEALTHCHECK --interval=30s --timeout=5s --start-period=40s --retries=3 \
  CMD curl -fsS http://127.0.0.1:8931/healthz || exit 1

ENTRYPOINT ["/usr/local/bin/entrypoint.sh"]
