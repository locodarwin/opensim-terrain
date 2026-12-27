# The build runs on the machine's own processor and makes a program for the one
# that is asked for, so images for other processors build quickly too.
FROM --platform=$BUILDPLATFORM docker.io/library/golang:1.26-alpine AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /opensim-terrain . && mkdir /data

FROM scratch
LABEL org.opencontainers.image.title="opensim-terrain" \
      org.opencontainers.image.source="https://github.com/locodarwin/opensim-terrain" \
      org.opencontainers.image.description="Makes and edits terrain for OpenSim regions in a web browser"
COPY --from=build /opensim-terrain /opensim-terrain
COPY --from=build --chown=65532:65532 /data /data
USER 65532:65532
ENV TERRAIN_ADDR=0.0.0.0:8347 TERRAIN_DATA=/data
VOLUME /data
EXPOSE 8347
ENTRYPOINT ["/opensim-terrain"]
