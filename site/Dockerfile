# syntax=docker/dockerfile:1
FROM --platform=$BUILDPLATFORM golang:1.23-alpine AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod ./
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/resume-site .
RUN mkdir /out/data

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/resume-site /resume-site
# Owned by the runtime user, so a new /data volume is writable.
COPY --from=build --chown=nonroot:nonroot /out/data /data
VOLUME /data
ENV CACHE_DIR=/data LISTEN=:8080
EXPOSE 8080
USER nonroot:nonroot
HEALTHCHECK --interval=1m --timeout=5s CMD ["/resume-site", "healthcheck"]
ENTRYPOINT ["/resume-site"]
