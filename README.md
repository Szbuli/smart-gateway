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
| [board](board) | Eagle schematic and layout of the Raspberry Pi header board |
| [docs](docs) | Installation guide |

## Hardware

The header board in `board/` carries:

- an MCP2515 CAN controller (8 MHz crystal) with an SN65HVD232 transceiver
- a 12 V input with an ST1S10 step-down converter
- an INA219 power monitor and a BME280 temperature and humidity sensor
- an RFM69HCW radio footprint, which no software in this repository uses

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
