# Smart gateway

A Raspberry Pi based smart home gateway. It connects custom CAN bus devices (alarm and relay controllers) and Zigbee devices to an MQTT broker, and registers them in Home Assistant through MQTT discovery.

```mermaid
flowchart LR
  can[CAN devices] <--> gw[mqtt-gateway]
  zigbee[Zigbee devices] <--> z2m[zigbee2mqtt]
  sensors[Pi status and onboard sensors] --> rm[resource-monitor]
  subgraph pi[Raspberry Pi]
    gw
    z2m
    rm
  end
  gw <--> broker[MQTT broker]
  z2m <--> broker
  rm --> broker
  broker <--> ha[Home Assistant]
```

## Repository layout

| Path | Contents |
|---|---|
| [firmware/mqtt-gateway](firmware/mqtt-gateway/README.md) | Java service that translates between CAN and MQTT |
| [firmware/resource-monitor](firmware/resource-monitor/README.md) | Python service that publishes Pi status and sensor readings |
| [firmware/zigbee2mqtt](firmware/zigbee2mqtt) | Example configuration for the stock [Zigbee2MQTT](https://www.zigbee2mqtt.io/) image |
| [firmware/docker-compose.yaml](firmware/docker-compose.yaml) | Runs the three services on the Pi |
| [board](board/README.md) | Eagle design files of the Raspberry Pi header board |
| [docs](docs) | [Installation guide](docs/raspberry-pi-setup.md) and [CAN protocol](docs/can-protocol.md) |

## Hardware

The [header board](board/README.md) powers the Pi from 12 V and connects it to the CAN bus. It also carries a power monitor and a temperature and humidity sensor.

Zigbee needs a separate USB adapter. The example configuration is for a CC2652R and expects it at `/dev/ttyUSB0`.

## Deploy

[Set up a gateway on a Raspberry Pi](docs/raspberry-pi-setup.md) describes the installation step by step, from the empty SD card to the running services.

### Operate

Run these in `~/smart-gateway` on the Pi:

```sh
sudo docker compose up --detach              # start, or apply new image versions
sudo docker compose logs -f -t               # follow the logs
sudo docker compose restart zigbee2mqtt      # restart one service
```

## Build and release images

Create a multi-platform builder once:

```sh
docker buildx create --driver=docker-container --name=multi --use
```

Then build and push from the directory of the service:

```sh
# in firmware/mqtt-gateway
docker buildx build -t szbuli/mqtt-gateway:latest -t szbuli/mqtt-gateway:<version> --platform linux/arm64,linux/arm64/v8 --push .

# in firmware/resource-monitor
docker buildx build -t szbuli/resource-monitor:latest -t szbuli/resource-monitor:<version> --platform linux/arm64,linux/arm64/v8 --push .
```

Finally, set the new version in `firmware/docker-compose.yaml`.

## License

[MIT](LICENSE)
