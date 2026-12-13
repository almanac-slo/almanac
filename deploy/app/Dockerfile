# Published application image: the embedded UI and the almanac executable on a minimal runtime.
# Base images are pinned by their multi-architecture index digest; scripts/check-image-pins.py keeps
# every Dockerfile and Compose file on the same digest for a given image.

# Build the browser assets with the pinned Node toolchain.
FROM --platform=$BUILDPLATFORM node:26.14.0-bookworm-slim@sha256:c54438ba7af5c051f986abcbd084d07111a0c442343f3c27941806a4dddcb57c AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

# Compile Almanac and embed the production UI.
FROM --platform=$BUILDPLATFORM golang:1.27.4-bookworm@sha256:ce59b41415e2524ae99926fe1f37ce48ba8c194dcbd2a56a65436cdcefa2bd34 AS source
WORKDIR /src
ENV GOTOOLCHAIN=local GOFLAGS=-mod=readonly
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY web/assets.go ./web/assets.go
COPY --from=web /src/web/dist ./web/dist

FROM source AS local-build
ARG TARGETARCH
ENV GOARCH=$TARGETARCH
ARG ALERT_ACCEPTANCE=false
# Keep compiled dependencies on the builder when Go source or embedded assets change.
RUN --mount=type=cache,id=almanac-go-build,target=/root/.cache/go-build \
    case "$ALERT_ACCEPTANCE" in \
      false) CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /out/almanac ./cmd/almanac ;; \
      true) CGO_ENABLED=0 go build -tags=alertacceptance -trimpath -ldflags='-s -w' -o /out/almanac ./cmd/almanac ;; \
      *) exit 2 ;; \
    esac

# Small runtime with TLS, certificate validation, and volume locking tools.
FROM debian:bookworm-slim@sha256:e67eeead736ff7bbe258ef088bff683635c561b1fcfefad0806c1df4ab49ce0e AS local
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates openssl curl util-linux \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd --gid 10001 almanac \
    && useradd --uid 10001 --gid 10001 --no-create-home --shell /usr/sbin/nologin almanac
COPY --from=local-build /out/almanac /usr/local/bin/almanac
COPY deploy/local/init.sh /usr/local/lib/almanac/init.sh
COPY deploy/local/init-test.sh /usr/local/lib/almanac/init-test.sh
USER 10001:10001
ENTRYPOINT []
CMD ["/usr/local/bin/almanac", "version"]

# Production builds cannot select the acceptance-only build tag.
FROM source AS build
ARG TARGETARCH
RUN --mount=type=cache,id=almanac-go-build,target=/root/.cache/go-build \
    GOARCH=$TARGETARCH CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /out/almanac ./cmd/almanac

FROM cgr.dev/chainguard/static:latest@sha256:9616212efb30553fb3426d2ce6dc82ff0c0199b209052683a76401331b654b80 AS runtime
COPY --from=build /out/almanac /usr/local/bin/almanac
USER 10001:10001
ENTRYPOINT []
CMD ["/usr/local/bin/almanac", "version"]
