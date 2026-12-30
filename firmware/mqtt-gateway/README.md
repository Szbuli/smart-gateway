# mqtt-gateway

Translates messages between the CAN bus and MQTT in both directions. It also tracks whether the CAN devices are alive and publishes their Home Assistant discovery configuration.

## Build and test

You need JDK 17 or 21. The Gradle wrapper downloads Gradle itself.

```sh
./gradlew test
./gradlew shadowJar    # creates build/libs/mqtt-gateway.jar
```

## Run

```sh
cp mqtt.example.properties mqtt.properties    # then fill in the broker details
java -jar build/libs/mqtt-gateway.jar
```

CAN access needs 64-bit ARM Linux, because the bundled SocketCAN library is built only for that, and an interface named `can0` that is already up.

| Option | Default | File |
|---|---|---|
| `--mqtt` | `./mqtt.properties` | broker connection and gateway name |
| `--gateway` | `./config.csv` | CAN to MQTT mapping |
| `--deviceTypes` | `./deviceTypes.json` | device names for Home Assistant |

In the Docker image `config.csv` and `deviceTypes.json` are built in, so changing them needs a new image. Only `mqtt.properties` is mounted from the host. See the [main README](../../README.md) for the image build and deployment.

## Configuration

### mqtt.properties

| Key | Meaning |
|---|---|
| `host`, `port` | MQTT broker; the connection always uses TLS |
| `username`, `password` | broker login |
| `mqttBaseTopic` | prefix of the gateway's own topics |
| `gatewayName` | name of this gateway, used in topics and in Home Assistant |

### config.csv

Each row maps one CAN topic ID to one MQTT topic.

| Column | Meaning |
|---|---|
| `can-id` | CAN topic ID, unique in the file |
| `mqtt-topic` | MQTT topic; may contain `${deviceId}`, and `${sensorId}` in discovery topics |
| `converter` | how the payload is translated, see below |
| `retain` | whether messages from CAN are published to MQTT as retained |

The gateway forwards only new MQTT messages to CAN, never retained ones. If you change a device setting while the gateway is stopped, set it again afterwards.

| Converter | CAN payload | MQTT payload |
|---|---|---|
| `uint8ToOnOff` | 1 byte, 0 or non-zero | `OFF` or `ON` |
| `uint8ToNumber` | 1 byte | decimal number |
| `uint16ToNumber` | 2 bytes | decimal number |
| `uint64ToNumber` | 8 bytes, big-endian | decimal number |
| `heartbeat` | ignored | `online`; `offline` after about 70 seconds of silence |
| `config/<type>` | device description | Home Assistant discovery JSON |

`<type>` is one of `switch`, `binary_sensor`, `connectivity_status`, `sensor` or `number`. The first four converters work in both directions; `heartbeat` and `config/<type>` only from CAN to MQTT.

### deviceTypes.json

Maps the numeric device type that a CAN device reports to the model and manufacturer shown in Home Assistant.

## Gateway status

Under `<mqttBaseTopic>/<gatewayName>/mqtt-gateway/` the gateway publishes `status`, and every two minutes the smoothed hourly rates `stats/processed`, `stats/process-error`, `stats/can-error` and `stats/mqtt-error`.
