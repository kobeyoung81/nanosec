# The business-unit module: one Go binary plus the business-console front end.
# The front end is a module-federation remote the portal loads from
# /plugins/business/; the service serves the same dist as its static root.
FROM kobeyoung81/base-node:26.13.1-alpine3.24-r3 AS web

WORKDIR /src/nanobusiness/web
COPY nanobusiness/web/package.json nanobusiness/web/package-lock.json ./
RUN --mount=type=cache,id=nanosec-npm,target=/root/.npm \
    npm ci --no-audit --no-fund --prefer-offline
COPY nanobusiness/web/ ./
RUN npm run build

FROM kobeyoung81/base-go:1.27.4-alpine3.24-r3 AS builder

WORKDIR /src
# go.sum is required now that the module imports nanoprotocol.
COPY go.mod go.sum ./
COPY nanogateway/go-workwx/ ./nanogateway/go-workwx/
RUN --mount=type=cache,id=nanosec-gomod,target=/root/go/pkg/mod \
    --mount=type=cache,id=nanosec-gocache,target=/root/.cache/go-build \
    go mod download

COPY . .

ARG VERSION=dev
ARG COMMIT=none
ARG BUILD_DATE=unknown
ARG LDFLAGS="-s -w -X github.com/kobeyoung81/nanosec/nanobusiness/internal/buildinfo.Version=${VERSION} -X github.com/kobeyoung81/nanosec/nanobusiness/internal/buildinfo.Commit=${COMMIT} -X main.date=${BUILD_DATE}"

RUN --mount=type=cache,id=nanosec-gomod,target=/root/go/pkg/mod \
    --mount=type=cache,id=nanosec-gocache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags "${LDFLAGS}" -o /bin/nanobusiness ./nanobusiness/cmd/nanobusiness

FROM kobeyoung81/base-runtime:alpine3.24.4-r3

ARG VERSION=dev
ARG COMMIT=none
ARG BUILD_DATE=unknown
RUN apk add --no-cache git
LABEL org.opencontainers.image.title="nanobusiness" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${COMMIT}" \
      org.opencontainers.image.created="${BUILD_DATE}" \
      org.opencontainers.image.source="https://github.com/kobeyoung81/nanosec/tree/master/nanobusiness" \
      org.opencontainers.image.licenses="AGPL-3.0-only"

COPY --from=builder /bin/nanobusiness /usr/local/bin/nanobusiness
COPY --from=web /src/nanobusiness/web/dist /app/web

ENV NANOSEC_BUSINESS_UI_DIR=/app/web
EXPOSE 8080
ENTRYPOINT ["nanobusiness"]
CMD ["serve"]
