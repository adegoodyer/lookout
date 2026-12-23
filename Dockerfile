# lookout - one Go binary with its templates and static files embedded. Nothing environment-specific is baked in:
# settings come from the environment at runtime.
#
# The build stage runs on the build machine's own platform (BUILDPLATFORM) and cross-compiles for the target, so a
# multi-arch image builds natively.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build

WORKDIR /src

# dependencies first, so a code change does not re-download modules
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY . .

# the release and commit are stamped in by the build (a release tag, or the commit for a branch build)
ARG RELEASE=dev
ARG COMMIT=unknown
ARG TARGETOS TARGETARCH
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
      -ldflags "-s -w -X main.release=${RELEASE} -X main.commit=${COMMIT}" -o /out/lookout ./cmd/lookout

# runtime: distroless static, non-root by default - no shell, no package manager; nothing is written to disk.
# Compose runs it as your own uid instead, so it can read repos only you can read.
FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=build /out/lookout /lookout

USER 65532:65532
EXPOSE 8080

# distroless has no curl, so the binary checks itself
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 CMD ["/lookout", "healthcheck"]

ENTRYPOINT ["/lookout"]
CMD ["serve"]
