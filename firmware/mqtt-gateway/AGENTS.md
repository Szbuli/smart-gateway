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

[docs/can-protocol.md](../../docs/can-protocol.md) describes the frames and the discovery payload. `config.csv` is the authoritative list of topic IDs and payload types; other lists, including the device firmware, have to follow it.

**uint16 values are unreliable above 255.** `NumberUtils.uint16ToInteger` drops the high byte, and `numberToUint16` writes little-endian while the reader expects big-endian. The byte order that the devices use is not confirmed, so ask before fixing either side. Until then keep CAN topic IDs at 255 or below, because discovery messages carry them as uint16.

`set_count` must not be retained: the broker would send the last count when the gateway starts, and the device would lose what it counted in the meantime.

## Common changes

- **New entity on an existing device:** add rows to `config.csv`: one for the state topic and, if none fits, one for discovery. No code change is needed.
- **New device type:** add it to `deviceTypes.json`, and add its topics to `config.csv`.
- **New converter:** add both directions to `GatewayConverter` and `CanMqttPayloadConverter`, then handle the name in both `switch` statements in `Gateway` (`toMqttPayload` and `toCan`). Add unit tests and a row to the converter table in the README.
- **New discovery type:** add a case to `DiscoveryManager.createSpecificEntityConfig`, with a new `HAEntityConfig` subclass if needed.
