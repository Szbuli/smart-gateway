# Sensor controller

A 15-input sensor board for a smart home. It reads wired alarm sensors and pulse counters, and reports them over CAN bus. The [smart gateway](../../README.md) forwards the messages to MQTT and registers the inputs in Home Assistant.

```mermaid
flowchart LR
  sensors[Alarm sensors, contacts, meters] --> board[Sensor controller]
  board <-->|CAN, 500 kbit/s| gw[mqtt-gateway on a Raspberry Pi]
  gw <--> broker[MQTT broker]
  broker <--> ha[Home Assistant]
```

## Features

- 15 inputs, each configurable as an alarm sensor or a pulse counter
- End-of-line resistor supervision: a cut or shorted sensor cable raises an alarm
- Counter values are saved every minute, so a restart or power cut loses at most the last minute of pulses
- Home Assistant discovery
- All settings are changed over MQTT and stored on the board
- [Firmware update over CAN](../../docs/can-ota.md), with automatic return to the previous version

## Layout

| Path | Contents |
|---|---|
| [app](app) | Firmware, for the STM32F103 board |
| [bootloader](bootloader) | Bootloader that selects the firmware to start |
| [tools](tools) | Build script |
| [tests](tests) | Tests that run the firmware in an emulator |
| [board/sensor-controller](../../board/sensor-controller) | Autodesk EAGLE schematic and board |

## Hardware

| Part | Type |
|---|---|
| Microcontroller | STM32F103R8T6 (64 KB flash, 20 KB RAM), 8 MHz crystal |
| Settings and counters | MB85RC256V FRAM on I2C |
| CAN transceiver | SN65HVD230 |
| Supply | 13.8 V nominal |

The two RJ45 sockets are wired in parallel, so boards can be chained. They carry both CAN and the supply:

| RJ45 pin | Signal |
|---|---|
| 1 | CAN H |
| 2 | CAN L |
| 3, 7, 8 | GND |
| 4, 5, 6 | 12 V supply, before the fuse |

Close jumper JP2 only on a board at the end of the bus. It connects the 120 Ω terminating resistor.

## Connect the sensors

The board compares each input with its own supply voltage, so the readings do not depend on the exact supply level.

| Resistance of the sensor loop | Example | Alarm sensor state |
|---|---|---|
| about 40 kΩ | sensor at rest | `OFF` |
| about 140 kΩ | sensor triggered | `ON` |
| open | contact open, cable cut | `ON` |
| short circuit | cable shorted | `ON` |

- **Door contact or switch:** put a 40.2 kΩ resistor in series with the contact, at the sensor end of the cable. A resistor at the board would hide a short circuit in the cable.
- **Alarm sensor with two signal levels:** choose the resistors so that the loop is about 40 kΩ at rest and about 140 kΩ when triggered.

## Set up a board

1. Connect **only one** unconfigured board to the bus. Every board without a device ID accepts the ID sent in the next step.
2. Publish the device ID, a number from 1 to 65534, to `smarthome/alarm_controller/config`. The board restarts and appears in Home Assistant.
3. Set the type of each input in use, in Home Assistant or by publishing to `smarthome/alarm_controller/<device ID>/sensor/<input>/config`:

   | Value | Type |
   |---|---|
   | `0` | not used (default) |
   | `1` | alarm sensor |
   | `3` | pulse counter, counts when the contact opens |
   | `4` | pulse counter, counts when the contact closes |

   The board restarts after every change. It ignores a value that is already set.

## MQTT topics

All topics start with `smarthome/alarm_controller/<device ID>/`. They keep the former name of the board, because Home Assistant identifies the entities by their topics.

| Topic | Direction | Payload |
|---|---|---|
| `sensor/<input>/state` | from the board | `ON` or `OFF`, on change and every minute |
| `sensor/<input>/count` | from the board | counter value, every minute |
| `sensor/<input>/set_count` | both | new counter value |
| `sensor/<input>/config` | both | input type |
| `status` | from the board | `online` or `offline`, from the heartbeat that the board sends every 30 seconds |
| `tamper` | from the board | `1` if the box is open, `0` if it is closed, on change and every minute. Only if `tamper/config` is `ON`. The switch must be closed while the box is closed. |
| `tamper/config` | to the board | `ON` or `OFF`, default `OFF` |
| `heartbeat/config` | to the board | `ON` or `OFF`: blinking of the status LED, default `ON`. The heartbeat message is always sent. |
| `factory_reset` | to the board | any number from 0 to 255 |

The CAN frame format is described in the [CAN protocol](../../docs/can-protocol.md). The IDs are defined twice and must match: in [can-ids.h](app/Core/Inc/CAN/can-ids.h) and in [config.csv](../mqtt-gateway/config.csv) of the gateway.

## Factory reset

Hold the reset-to-defaults button (S2, connected to PB8), restart the board with S1, and keep S2 pressed for 5 seconds until the LED blinks rapidly. This clears the device ID and the input types, but keeps the counter values.

## Build and flash

1. Install [VS Code](https://code.visualstudio.com) and its [STM32 extension](https://marketplace.visualstudio.com/items?itemName=stmicroelectronics.stm32-vscode-extension).
2. Open the root folder of the repository. Choose `firmware/sensor-controller/app` with the command **CMake: Select Active Folder**, and let the extension set up the project and download the compiler. The versions are pinned in `app/.settings/bundles.store.json`.
3. Build the release files. This needs Python 3.9 or newer, and uses the compiler of the extension:

   ```sh
   python firmware/sensor-controller/tools/build.py
   ```

4. Flash a board for the first time: connect an ST-LINK to the `PROGRAMMER` header (SWCLK, GND, SWDIO), power the board, and run this command. It erases the whole chip, writes the bootloader and the firmware, verifies them and restarts the board.

   ```sh
   STM32_Programmer_CLI -c port=SWD freq=480 mode=UR reset=HWrst -e all -w firmware/sensor-controller/build/sensor-controller-<version>.hex -v -rst
   ```

   `STM32_Programmer_CLI` is part of STM32CubeProgrammer. The extension also installs it, in `%LOCALAPPDATA%\stm32cube\bundles\programmer\<version>\bin`. If it reports `Cannot connect to access port 0` or `DEV_TARGET_CMD_ERR`, use a lower `freq`: the default 4000 kHz can be too fast for the cable.
5. Install later versions [over CAN](../../docs/can-ota.md).

Flashing does not erase the settings and the counters, because they are in the FRAM.

**Debug the sensor controller** in VS Code builds and writes only the firmware, so the board needs the bootloader from step 4. If the board was updated over CAN since then, repeat step 4 first. Otherwise the bootloader may start the updated firmware instead of yours.

The firmware can be at most 30,688 bytes. It fits only with size optimization (`-Os`), which is set in both presets of `CMakePresets.json`.

Set `VERSION_MAJOR`, `VERSION_MINOR` and `VERSION_PATCH` in [home_config.h](app/Core/Inc/config/home_config.h) before a release. Home Assistant shows this version. Keep `VERSION_MAJOR` above 0, because the gateway treats 0 as a request to remove the entity.

The pin and peripheral settings are in `f103_alarm_modul.ioc`, which [STM32CubeMX](https://www.st.com/en/development-tools/stm32cubemx.html) opens. Only changes to these need CubeMX. Put your own code between the `USER CODE` markers in generated files, or the next code generation deletes it.

CubeMX overwrites `cmake/stm32cubemx/CMakeLists.txt`, which lists the generated sources. Add your own source files to `CMakeLists.txt` in the project folder. The firmware is linked with [slot.ld](../stm32-common/slot.ld), not with the generated `STM32F103xx_FLASH.ld`.

### Source code

| File in `Core/Src` | Purpose |
|---|---|
| `freertos.c` | FreeRTOS tasks and the startup sequence |
| `sensors/adc/home_adc.c` | reads the inputs 10 times a second, debounces them and counts pulses |
| `sensors/input/switch.c` | tamper switch |
| `CAN/can_support.c` | sends and receives CAN messages |
| `config/home_config.c` | settings, factory reset |
| `config/ha_auto_discovery.c` | Home Assistant discovery messages |
| `eeprom/eeprom.c` | FRAM access |
| [stm32-common](../stm32-common/README.md) | firmware update and bootloader |

## License

[MIT](../../LICENSE)
