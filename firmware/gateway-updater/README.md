# gateway-updater

Keeps the services of a gateway, and the firmware of the devices on its CAN bus, at the versions in [`docker-compose.yaml`](../docker-compose.yaml) on the `master` branch.

## What it does

Every night between 3:00 and 3:30 it downloads the compose file. If the file changed, the updater:

1. downloads the new images while the old versions keep running
2. replaces the services that changed one by one, and waits each time until the new version has run for three minutes without a restart
3. replaces the file on the gateway when all of them work
4. removes the images that it replaced

If a service stops, restarts more than once or is not stable after twelve minutes, the updater starts the previous versions again and removes the images of the failed ones. One restart is allowed, because a service can time out at its start on a slow Pi. An interrupted update continues the next night.

Other images on the gateway are not removed, for example those of versions that you tried by hand.

It does not try a failed version of the file again, but waits for the next change.

### The updater itself

At the end it compares `docker-compose.updater.yaml` with the one on `master`. If it changed, the updater downloads the new image and starts a helper container, `gateway-updater-helper`, because it stops when its own container is replaced. The helper runs the old version of the updater and

1. replaces the updater
2. waits until the new version has run for three minutes without a restart and is connected to the broker
3. starts the previous version again if it does not work
4. removes itself

After a power cut the helper continues where it was. The replaced image is removed the next night.

### CAN devices

If the services are up to date and work, the updater continues with the CAN devices:

1. It listens for the heartbeat of the devices for 70 seconds.
2. If a device runs another version than the one under `x-can-firmware`, it downloads that version from the [releases](https://github.com/Szbuli/smarthome/releases) and installs it [over CAN](../../docs/can-ota.md), one device after the other. A lower version is installed too.
3. It watches the new firmware for 20 seconds and then confirms it. Without the confirmation the device returns to the previous version.

The relays of a relay controller switch off when it restarts. Only the ones with [power outage memory](../relay-controller/README.md#state-of-the-relays) switch on again.

If a device rejects a version, the updater does not install that version again on any device of this type on this gateway. An interrupted transfer is tried again the next night. On a gateway without `can0` nothing happens.

## Home Assistant

The gateway appears as `Updater - <name>` with four entities: whether the updater is online, and the results of the last update of the services (`update`), of the CAN devices (`can-update`) and of the updater itself (`self-update`):

| State | Meaning |
|---|---|
| `current` | there was nothing to update |
| `updated` | the new version was installed and works |
| `rolled back` | the new version of a service or of the updater failed, and the previous one is running |
| `failed` | the update could not be done; the `message` attribute has the reason |

## Install

See [Turn on automatic updates](../../docs/raspberry-pi-setup.md#7-turn-on-automatic-updates). The updater takes the broker and the device name from the `settings.ini` of `resource-monitor`.

It controls Docker through `/var/run/docker.sock`, which amounts to full control of the Pi.

## Operate

Run these in `~/smart-gateway` on the Pi.

```sh
sudo docker kill --signal HUP gateway-updater    # update now
sudo docker logs --tail 50 gateway-updater       # show the last results
```

Update a CAN device by hand, or show its version. Its ID is the one in its MQTT topics:

```sh
sudo docker exec gateway-updater gateway-updater can info relay-controller 5
sudo docker exec gateway-updater gateway-updater can update relay-controller 5 1.2.0
sudo docker exec gateway-updater gateway-updater can update relay-controller 5 /gateway/relay-controller-1.3.0.ota
```

The last one installs a package that you copied to `~/smart-gateway`. Do not interrupt an update, or the device returns to the previous version. The next night the updater installs the version in the compose file again.

If the updater does not run, or is older than 1.4.0, which cannot update itself, copy `docker-compose.updater.yaml` of `master` to `~/smart-gateway` on the Pi, then run:

```sh
sudo docker compose -f docker-compose.updater.yaml up --detach
```

### Try another version

An update overwrites changes made to `docker-compose.yaml` on the Pi, so stop the updater first:

```sh
sudo docker stop gateway-updater
```

Then change the version in `docker-compose.yaml` and run `sudo docker compose up --detach`. Afterwards, `sudo docker start gateway-updater` turns the updates on again.

To try a rejected version again, delete `docker-compose.rejected`, `docker-compose.updater.rejected` for the updater, or `can-firmware.rejected` for the firmware of the CAN devices.

## Develop

```sh
go test ./...
docker build -t gateway-updater:test . && bash tests/e2e.sh gateway-updater:test    # on Linux
```
