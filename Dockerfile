FROM docker.io/library/golang:1.26-alpine AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /opensim-terrain .

FROM scratch
COPY --from=build /opensim-terrain /opensim-terrain
USER 65532:65532
ENV TERRAIN_ADDR=0.0.0.0:8347
EXPOSE 8347
ENTRYPOINT ["/opensim-terrain"]
