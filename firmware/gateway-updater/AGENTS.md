# gateway-updater

Go service that installs the compose file of `master` on a gateway, and the firmware of the CAN devices. Usage is in [README.md](README.md); shared conventions are in the [root AGENTS.md](../../AGENTS.md).

## Commands

```sh
gofmt -l .
go vet ./...
go test ./...
```

`tests/e2e.sh <image>` tests the image with a real Docker and MQTT broker, started with `docker-compose.updater.yaml`. It creates containers named `gateway-updater`, `broker`, `web`, `house-service` and `house-can`, and restarts Docker, so do not run it on a gateway.

## Structure

- `main.go`: schedule and signals. SIGHUP starts an update.
- `update.go`: the update itself, including check and rollback. It uses Docker through the `Docker` interface, which `update_test.go` replaces with a fake.
- `self.go`: the update of the updater, in a helper container. It uses the same check and rollback in `update.go`.
- `docker.go`: runs the `docker` command line client
- `devices.go`: the update of the CAN devices. `command.go` does the same by hand.
- `internal/canota`: the uploader. `tests/test_ota.py` of both controllers runs it through `testpipe` with the real firmware code in an emulator, so run them after every change here.
- `mqtt.go`: Home Assistant entities
- `settings.go`: reads the `settings.ini` of `resource-monitor`

## Keep in mind

- A bug here can break all gateways at once. The helper only restores an updater that does not run or does not connect to the broker, not one that fails at the next update. Cover every change of `update.go` with a test, including its failure cases.
- The gateway directory is mounted at `/gateway`, but Docker resolves bind mounts on the host. Therefore Compose gets the host path as project directory, which also gives the project the same name as when it is started by hand.
- The image uses the Docker 28 client on purpose: newer clients refuse the older Docker versions that may run on the gateways.
- `resource-monitor` reads the same `settings.ini` with its own parser, so keep the two compatible. `%%` means `%`.