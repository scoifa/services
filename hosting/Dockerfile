FROM --platform=$BUILDPLATFORM docker.io/library/golang:1.26.12-alpine3.25@sha256:4d2cf55d41880773be5cf6ad35fbdd53d3555d44e476a7892594482eac973bbe AS build
WORKDIR /src
ENV GOTOOLCHAIN=local
ARG TARGETOS
ARG TARGETARCH
ARG BUNDLE_SHA256
COPY go.mod ./
COPY cmd/project-site ./cmd/project-site
COPY internal ./internal
COPY --from=bundle / /rootfs/bundle/
RUN CGO_ENABLED=0 go run ./cmd/project-site -verify -bundle /rootfs/bundle -sha256 "$BUNDLE_SHA256" \
    && find /rootfs/bundle -type d -exec chmod 0555 '{}' + \
    && find /rootfs/bundle -type f -exec chmod 0444 '{}' +
RUN CGO_ENABLED=0 GOOS="$TARGETOS" GOARCH="$TARGETARCH" \
    go build -trimpath -ldflags="-s -w" -o /project-site ./cmd/project-site

FROM scratch
ARG BUNDLE_SHA256
ENV SCOIFA_BUNDLE_SHA256=$BUNDLE_SHA256
LABEL org.scoifa.bundle.sha256=$BUNDLE_SHA256
COPY --from=build /project-site /project-site
COPY --from=build --chown=0:0 /rootfs/ /
USER 65532:65532
EXPOSE 8080
HEALTHCHECK --interval=5s --timeout=3s --retries=3 CMD ["/project-site", "-check"]
ENTRYPOINT ["/project-site"]
