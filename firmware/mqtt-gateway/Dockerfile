FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine AS build

ARG TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go VERSION ./
COPY internal internal
RUN CGO_ENABLED=0 GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /mqtt-gateway .

FROM scratch AS runtime

COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /mqtt-gateway /usr/src/mqtt-gateway
COPY config.csv deviceTypes.json /usr/src/

WORKDIR /usr/src

ENTRYPOINT ["./mqtt-gateway"]
