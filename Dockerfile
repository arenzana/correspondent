# syntax=docker/dockerfile:1
#
# Correspondent: one static binary with the reader UI embedded, on distroless.
# Base images are pinned by digest; Dependabot proposes updates.

FROM --platform=$BUILDPLATFORM node:26-alpine@sha256:454d0b047f8c94058fee4e5c4c05c6ff84eb61989321c334cbb6f343f295a9eb AS ui
WORKDIR /src/ui
COPY ui/package.json ui/package-lock.json ./
RUN npm ci --ignore-scripts
COPY ui/ ./
RUN npm run check && npm run build

FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine@sha256:373193bcdbf03ded14f4fce730caddd5fd877bebf719d7829c50a75589e45c8d AS go
ARG TARGETOS TARGETARCH VERSION=dev COMMIT=
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY . .
COPY --from=ui /src/web/dist ./web/dist
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -buildvcs=false -o /out/correspondent \
      -ldflags="-s -w -X github.com/arenzana/correspondent/internal/version.Version=${VERSION} -X github.com/arenzana/correspondent/internal/version.Commit=${COMMIT}" \
      ./cmd/correspondent \
 && mkdir -p /out/data

# Distroless static: no shell, no package manager, CA roots and tzdata only.
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
ARG VERSION=dev COMMIT=
LABEL org.opencontainers.image.title="Correspondent" \
      org.opencontainers.image.description="Self-hosted feed reader with a Reeder-compatible API" \
      org.opencontainers.image.source="https://github.com/arenzana/correspondent" \
      org.opencontainers.image.licenses="MIT" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${COMMIT}"
COPY --from=go /out/correspondent /correspondent
# The data directory must exist, owned by the nonroot user, so a fresh named
# volume inherits the right ownership.
COPY --from=go --chown=65532:65532 /out/data /data
ENV CORRESPONDENT_DATA=/data \
    CORRESPONDENT_ADDR=:8080
VOLUME /data
EXPOSE 8080
USER 65532:65532
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 CMD ["/correspondent", "healthcheck"]
ENTRYPOINT ["/correspondent"]
CMD ["serve"]
