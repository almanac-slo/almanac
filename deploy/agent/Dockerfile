# Published agent image: the outbound-only almanac-agent executable on a minimal runtime.
# Base images are pinned by their multi-architecture index digest; scripts/check-image-pins.py keeps
# every Dockerfile and Compose file on the same digest for a given image.

FROM --platform=$BUILDPLATFORM golang:1.27.4-bookworm@sha256:ce59b41415e2524ae99926fe1f37ce48ba8c194dcbd2a56a65436cdcefa2bd34 AS build
WORKDIR /src
ENV GOTOOLCHAIN=local GOFLAGS=-mod=readonly
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
# Reuse compiled dependencies from the app image build on the same builder.
ARG TARGETARCH
RUN --mount=type=cache,id=almanac-go-build,target=/root/.cache/go-build \
    GOARCH=$TARGETARCH CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /out/almanac-agent ./cmd/almanac-agent

# The local launcher and end-to-end fixtures use a shell to stage private files.
FROM debian:bookworm-slim@sha256:e67eeead736ff7bbe258ef088bff683635c561b1fcfefad0806c1df4ab49ce0e AS local
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd --gid 10001 almanac \
    && useradd --uid 10001 --gid 10001 --no-create-home --shell /usr/sbin/nologin almanac
COPY --from=build /out/almanac-agent /usr/local/bin/almanac-agent
USER 10001:10001
# The executable has one command: run --backend-url=… --token-file=… [--ca-file=…]; the token file is mounted privately.
ENTRYPOINT ["/usr/local/bin/almanac-agent"]
CMD ["run"]

FROM cgr.dev/chainguard/static:latest@sha256:9616212efb30553fb3426d2ce6dc82ff0c0199b209052683a76401331b654b80 AS runtime
COPY --from=build /out/almanac-agent /usr/local/bin/almanac-agent
USER 10001:10001
ENTRYPOINT ["/usr/local/bin/almanac-agent"]
CMD ["run"]
