FROM golang:1.27.5-alpine AS build

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go VERSION ./
COPY internal internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /gateway-updater .

FROM docker:28-cli AS runtime

COPY --from=build /gateway-updater /usr/local/bin/gateway-updater

ENTRYPOINT ["gateway-updater"]
