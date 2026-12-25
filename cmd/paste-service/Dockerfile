FROM --platform=$BUILDPLATFORM docker.io/library/golang:1.26.12-alpine3.25@sha256:d8fb4fff81351d1107e8cf6e1e542e556dcb78bb55e70631c65813e4a4e685dd AS build
WORKDIR /src
ENV GOTOOLCHAIN=local
ARG TARGETOS
ARG TARGETARCH
COPY go.mod ./
COPY cmd/paste-service ./cmd/paste-service
RUN CGO_ENABLED=0 GOOS="$TARGETOS" GOARCH="$TARGETARCH" \
    go build -trimpath -ldflags="-s -w" -o /paste-service ./cmd/paste-service

FROM scratch
COPY --from=build /paste-service /paste-service
USER 65532:65532
EXPOSE 8080
HEALTHCHECK --interval=5s --timeout=3s --retries=3 \
    CMD ["/paste-service", "-check", "http://127.0.0.1:8080/healthz"]
ENTRYPOINT ["/paste-service"]
