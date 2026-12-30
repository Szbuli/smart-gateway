# mqtt-gateway

Java service that bridges CAN and MQTT. Usage and configuration are in [README.md](README.md); shared conventions are in the [root AGENTS.md](../../AGENTS.md).

## Commands

```sh
./gradlew test
./gradlew test --tests '*CanMqttTopicConverterTest'
./gradlew shadowJar
```

The code targets Java 11, so do not use newer language features, even though the image runs Java 17. Opening the CAN socket works only on arm64 Linux; elsewhere, rely on unit tests.

## Data flow

- CAN to MQTT: `CanReceiveThread` → `Gateway.processIncomingCanMessage` → payload converter, `HeartBeatService` or `DiscoveryManager` → `MqttManager`
- MQTT to CAN: `MqttListener` (HiveMQ callback) → `Gateway.processIncomingMqttMessage` → `CanSendThread.sendCanQueue` → `CanSendThread`

The gateway subscribes to every topic in `config.csv` except the `config/*` rows, using `noLocal` so that it does not receive its own messages.

`HeartBeatService` opens a separate MQTT connection for each CAN device, so that each has its own last will. If the gateway dies, the broker marks every device offline.

`sendCanQueue` holds 100 messages, and `put` blocks the MQTT callback when it is full.

## CAN protocol

Frames use 29-bit extended IDs: `(topicId << 16) | deviceId`. The topic ID is the `can-id` column of `config.csv`.

Payload of a discovery message (`config/*` converters):

| Bytes | Meaning |
|---|---|
| 0-2 | firmware version: major, minor, patch |
| 3 | device type, looked up in `deviceTypes.json` |
| 4-5 | CAN topic ID of the entity's state topic, big-endian; also used as `sensorId` |
| 6-7 | optional: CAN topic ID of the availability topic, big-endian |

A 0 in the first byte requests removal of the entity: the gateway publishes an empty discovery message.

**uint16 values are unreliable above 255.** `NumberUtils.uint16ToInteger` drops the high byte, and `numberToUint16` writes little-endian while the reader expects big-endian. The byte order that the devices use is not confirmed, so ask before fixing either side. Until then keep CAN topic IDs at 255 or below, because discovery messages carry them as uint16.

## Common changes

- **New entity on an existing device:** add rows to `config.csv`: one for the state topic and, if none fits, one for discovery. No code change is needed.
- **New device type:** add it to `deviceTypes.json`, and add its topics to `config.csv`.
- **New converter:** add both directions to `GatewayConverter` and `CanMqttPayloadConverter`, then handle the name in both `switch` statements in `Gateway` (`toMqttPayload` and `toCan`). Add unit tests and a row to the converter table in the README.
- **New discovery type:** add a case to `DiscoveryManager.createSpecificEntityConfig`, with a new `HAEntityConfig` subclass if needed.
