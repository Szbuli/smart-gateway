# Set up a gateway on a Raspberry Pi

This guide takes you from an empty SD card to a running gateway.

> Last tried on 2026-12-31 on a Raspberry Pi Zero 2 W with a new installation of Raspberry Pi OS based on Debian 13. The configuration came from [an earlier card](#replace-the-sd-card), not from the example files.

## Before you start

You need:

- a 64-bit capable Raspberry Pi; a Zero 2 W is enough
- an SD card, and a computer to write it
- the [header board](../board/gateway/README.md), if you use CAN devices; an MCP2515 module with an 8 MHz crystal also works
- a Zigbee USB adapter that [Zigbee2MQTT supports](https://www.zigbee2mqtt.io/guide/adapters/), if you use Zigbee devices; the example configuration is for a CC2652R stick such as the Electrolama zzh
- the host name, port, user name and password of your MQTT broker

The broker must support MQTT 5 and accept TLS connections with a certificate from a public authority such as Let's Encrypt. The services reject self-signed certificates.

Choose a short, unique name for each gateway, such as `house`. This guide writes it as `<name>`.

## 1. Install the operating system

1. Start [Raspberry Pi Imager](https://www.raspberrypi.com/software/) and choose your Pi, then **Raspberry Pi OS Lite (64-bit)**. The 32-bit version does not work, because the images are built only for 64-bit ARM.
2. In the customisation step, set:
   - the host name, for example `rpi-<name>`
   - a user name, such as `pi`
   - the Wi-Fi network, unless you use a cable
   - your time zone
   - SSH access, preferably with a public key
3. Write the card, start the Pi with it and log in:

   ```sh
   ssh pi@rpi-<name>.local
   ```

4. Update the system:

   ```sh
   sudo apt update && sudo apt full-upgrade -y
   sudo apt install -y git
   sudo reboot
   ```

Give the Pi a fixed address in your router, so that you can always find it.

### More swap on a Pi with 512 MB of memory

Raspberry Pi OS based on Debian 13 sizes its swap itself. On Debian 12 and older, set it to 1000 MB, because the default is too small for three services. In `/etc/dphys-swapfile` set `CONF_SWAPSIZE=1000`, then run:

```sh
sudo dphys-swapfile swapoff
sudo dphys-swapfile setup
sudo dphys-swapfile swapon
```

## 2. Set up the CAN interface

Skip this step if the gateway has no CAN devices.

1. Turn off the Pi, fit the header board and turn the Pi on again. If you use a separate MCP2515 module, wire it like this:

   | Pi header pin | Signal | Module |
   |---|---|---|
   | 1 | 3.3 V | VCC of the MCP2515 |
   | 2 | 5 V | VCC of the transceiver, see below |
   | 6 | GND | GND |
   | 19 | MOSI | SI |
   | 21 | MISO | SO |
   | 23 | SCLK | SCK |
   | 24 | CE0 | CS |
   | 32 | GPIO 12 | INT |

   Many modules have a 5 V transceiver (TJA1050) on the same supply as the MCP2515. Do not simply power such a module from 5 V, because its outputs would then put 5 V on the Pi's 3.3 V pins. The transceiver needs its own 5 V supply wire.

2. Add these lines to the end of `/boot/firmware/config.txt`, under an `[all]` line. On Debian 11 and older the file is `/boot/config.txt`.

   ```ini
   dtparam=spi=on
   dtoverlay=mcp2515-can0,oscillator=8000000,interrupt=12
   ```

3. Create a service that brings the interface up at every boot. The bit rate has to match your CAN devices.

   ```sh
   sudo tee /etc/systemd/system/can0.service > /dev/null <<'EOF'
   [Unit]
   Description=Bring up the can0 interface
   BindsTo=sys-subsystem-net-devices-can0.device
   After=sys-subsystem-net-devices-can0.device
   Before=docker.service

   [Service]
   Type=oneshot
   RemainAfterExit=yes
   ExecStart=/sbin/ip link set can0 up type can bitrate 500000
   ExecStart=/sbin/ip link set can0 txqueuelen 400
   ExecStop=/sbin/ip link set can0 down

   [Install]
   WantedBy=multi-user.target
   EOF
   sudo systemctl enable can0.service
   sudo reboot
   ```

4. Check the interface. The output should contain `state ERROR-ACTIVE` and `bitrate 500000`:

   ```sh
   ip -details link show can0
   ```

   If `can0` does not exist, check whether the driver found the controller: `ls /sys/bus/spi/devices/spi0.0/net/` should list `can0`.

5. Check that messages arrive from the devices. Stop with Ctrl+C.

   ```sh
   sudo apt install -y can-utils
   candump can0
   ```

   [CAN protocol](can-protocol.md) explains the IDs. To send a test frame, use an ID that no device listens to:

   ```sh
   cansend can0 456#43414E2054657374
   ```

## 3. Install Docker

Follow [Docker's instructions for Debian](https://docs.docker.com/engine/install/debian/#install-using-the-repository), which also apply to the 64-bit Raspberry Pi OS. Include the `docker-compose-plugin` package. Then check both:

```sh
sudo docker run --rm hello-world
sudo docker compose version
```

### Keep dhcpcd away from Docker on Debian 11 and older

There, `dhcpcd` manages the network and also handles the virtual interfaces that Docker creates at every container start. Its memory use grew to about 200 MB on a gateway where containers had restarted thousands of times. Exclude these interfaces:

```sh
printf '\ndenyinterfaces veth*\n' | sudo tee -a /etc/dhcpcd.conf
sudo reboot
```

If the file has `interface` or `ssid` lines, move the new line above the first one, because the options after them apply only to that interface or network. Newer versions use NetworkManager and do not need this.

## 4. Create the configuration

1. Download the repository and copy the files you need:

   ```sh
   git clone --depth 1 https://github.com/Szbuli/smarthome.git ~/smart-gateway-repo
   mkdir -p ~/smart-gateway/mqtt-gateway ~/smart-gateway/resource-monitor ~/smart-gateway/zigbee2mqtt
   cd ~/smart-gateway-repo/firmware
   cp docker-compose.yaml ~/smart-gateway/
   cp .env.example ~/smart-gateway/.env
   cp mqtt-gateway/mqtt.example.properties ~/smart-gateway/mqtt-gateway/mqtt.properties
   cp resource-monitor/settings.ini.example ~/smart-gateway/resource-monitor/settings.ini
   cp zigbee2mqtt/configuration.CC2652R.example.yaml ~/smart-gateway/zigbee2mqtt/configuration.yaml
   cd ~/smart-gateway
   chmod 600 mqtt-gateway/mqtt.properties resource-monitor/settings.ini zigbee2mqtt/configuration.yaml
   ```

2. In `.env`, remove the services that this gateway does not need from `COMPOSE_PROFILES`: `can` is `mqtt-gateway` and `zigbee` is `zigbee2mqtt`. `resource-monitor` always runs.

3. Edit the three configuration files, for example with `nano`. Fill in the broker details in each, and set the name:

   | File | Set |
   |---|---|
   | `mqtt-gateway/mqtt.properties` | `gatewayName=<name>` |
   | `resource-monitor/settings.ini` | `deviceName = <name>` |
   | `zigbee2mqtt/configuration.yaml` | `base_topic: zigbee2mqtt/<name>` |

   If the Pi has a BME280, an INA219 or a tamper switch, turn it on in `settings.ini`. The BME280 and the INA219 also need I2C: `sudo raspi-config nonint do_i2c 0`.

4. If you use Zigbee, make sure that the adapter has coordinator firmware. Zigbee2MQTT describes [how to flash CC2652 adapters](https://www.zigbee2mqtt.io/guide/adapters/zstack.html), and Electrolama has [instructions for the zzh](https://support.electrolama.com/radio-docs/). Then check that the adapter is `/dev/ttyUSB0`. If it is not, set `ZIGBEE_DEVICE` in `.env`. Leave the port in `configuration.yaml` as it is. The example is for CC2652 adapters; for others, change [`adapter`](https://www.zigbee2mqtt.io/guide/configuration/adapter-settings.html), for example to `ember` for EFR32 adapters such as the Sonoff Dongle Plus V2.

   ```sh
   ls -l /dev/serial/by-id/
   ```

5. Check that the Pi reaches the broker and trusts its certificate. The result should be `Verify return code: 0 (ok)`:

   ```sh
   openssl s_client -connect <broker>:8883 -servername <broker> </dev/null 2>/dev/null | grep 'Verify return code'
   ```

## 5. Start the services

```sh
cd ~/smart-gateway
sudo docker compose up --detach
```

The services start again by themselves after a reboot.

## 6. Check the result

1. All services should be `Up`, and stay so for a few minutes:

   ```sh
   sudo docker compose ps
   ```

2. The logs should show that the services connected to the broker: `connected to mqtt` from `mqtt-gateway` and from `resource-monitor`.

   ```sh
   sudo docker compose logs --tail 50
   ```

3. In Home Assistant, the MQTT integration should list `Mqtt gateway - <name>` and `Resource monitor - <name>`.
4. To add Zigbee devices, open `http://rpi-<name>.local:8080` and select **Permit join**. New devices can join for about 4 minutes.

   This page has no password, so keep port 8080 inside your home network.

## 7. Turn on automatic updates

`gateway-updater` checks every night between 3:00 and 3:30 whether `firmware/docker-compose.yaml` changed on `master`, and applies it. If a changed service does not work, it restores the previous version. It also updates the firmware of the CAN devices, and their relays switch off for a moment. The [gateway-updater README](../firmware/gateway-updater/README.md) describes this in detail.

Anyone who can change `master` can then run software on your gateway and CAN devices, so protect your GitHub account with two-factor authentication.

```sh
cp ~/smart-gateway-repo/firmware/docker-compose.updater.yaml ~/smart-gateway/
cd ~/smart-gateway
sudo docker compose -f docker-compose.updater.yaml up --detach
```

Home Assistant should now list `Updater - <name>`. Start the first update by hand and watch it, then stop the log with Ctrl+C:

```sh
sudo docker kill --signal HUP gateway-updater
sudo docker logs --tail 20 -f gateway-updater
```

## Replace the SD card

Save the configuration from the old card and use it on the new one. It also holds the key and the device list of your Zigbee network. Do not start `zigbee2mqtt` with the example configuration instead: it creates a new network, and you would have to pair every device again.

1. Save the configuration on the old system. If the gateway has no Zigbee adapter, leave out the first command.

   ```sh
   sudo docker stop zigbee2mqtt
   sudo tar czf ~/gateway-backup.tgz -C ~/smart-gateway .
   sudo chown $USER ~/gateway-backup.tgz
   ```

2. Copy it to your computer. The file contains passwords, so keep it private.

   ```sh
   scp pi@rpi-<name>.local:gateway-backup.tgz .
   ```

3. Turn off the Pi with `sudo poweroff` and change the card. Keep the old card unchanged until the new one works, so that you can go back to it.
4. Follow steps 1 to 3 of this guide with the new card. SSH warns that the host key changed. Remove the old key with `ssh-keygen -R rpi-<name>.local`.
5. Copy the file to the new system:

   ```sh
   scp gateway-backup.tgz pi@rpi-<name>.local:
   ```

6. Instead of step 4, restore the configuration on the Pi:

   ```sh
   mkdir -p ~/smart-gateway
   sudo tar xzf ~/gateway-backup.tgz -C ~/smart-gateway
   rm ~/gateway-backup.tgz
   ```

   If the Pi has a BME280 or an INA219, also turn on I2C: `sudo raspi-config nonint do_i2c 0`.

7. Continue with steps 5 and 6. If the gateway had automatic updates, start them again:

   ```sh
   cd ~/smart-gateway
   sudo docker compose -f docker-compose.updater.yaml up --detach
   ```

## Troubleshooting

| Symptom | Likely cause |
|---|---|
| `can0` does not exist | The lines in `config.txt` are missing or under the wrong section. Check `sudo dmesg \| grep mcp251`. |
| `can0` is up, but `candump` shows nothing | Wrong bit rate, wiring or termination |
| `resource-monitor` logs `mqtt:` errors | It cannot reach the broker or does not trust its certificate. Repeat the last check of step 4. |
| `mqtt-gateway` runs, but no CAN messages get through | `can0` is missing or down: check it with `ip -details link show can0`. The log shows `CAN error` only when a command is sent to a device. After you fix the interface, the service continues by itself. |
| `zigbee2mqtt` does not start | The adapter is missing or has another device name |
| Docker reports a timeout while it downloads an image | Usually temporary. Run the command again. |
| A bind mount error from Docker | A configuration file from step 4 is missing, or you did not start Docker Compose in `~/smart-gateway` |

For updates and daily operation, see [Operate](../README.md#operate) in the main README.
