# syntax=docker/dockerfile:1
# The build stage runs on the builder's own platform and cross-compiles for the
# target, so a multi-arch image needs no emulation.
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
ARG VERSION=dev
# TAGS=otel adds the OpenTelemetry exporter (ADR 0006); the default image has none.
ARG TAGS=""
ARG TARGETOS=linux
ARG TARGETARCH=amd64
ENV CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH
RUN go build -trimpath -tags "${TAGS}" -ldflags "-s -w -X github.com/issamYahiaoui/llm-replay-proxy/internal/cli.Version=${VERSION}" -o /out/tape ./cmd/tape \
 && go build -trimpath -ldflags "-s -w" -o /out/fakellm ./cmd/fakellm \
 && mkdir -p /out/tapes

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /out/tape /out/fakellm /
COPY --from=build --chown=65532:65532 /out/tapes /tapes
USER 65532:65532
ENV TAPE_TAPES=/tapes TAPE_LISTEN=0.0.0.0:8787
EXPOSE 8787
ENTRYPOINT ["/tape"]
CMD ["serve"]
