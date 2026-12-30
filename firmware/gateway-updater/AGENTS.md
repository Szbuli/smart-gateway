# gateway-updater

Go service that installs the compose file of `master` on a gateway. Usage is in [README.md](README.md); shared conventions are in the [root AGENTS.md](../../AGENTS.md).

## Commands

```sh
gofmt -l .
go vet ./...
go test ./...
```

`tests/e2e.sh <image>` tests the image with a real Docker and MQTT broker. It creates containers named `gateway-updater`, `broker`, `web`, `house-service` and `house-can`, so do not run it on a gateway.

## Structure

- `main.go`: schedule and signals. SIGHUP starts an update.
- `update.go`: the update itself, including check and rollback. It uses Docker through the `Docker` interface, which `update_test.go` replaces with a fake.
- `docker.go`: runs the `docker` command line client
- `mqtt.go`: Home Assistant entities
- `settings.go`: reads the `settings.ini` of `resource-monitor`

## Keep in mind

- A bug here can break all gateways at once, and the updater cannot repair itself. Cover every change of `update.go` with a test, including its failure cases.
- `connectedMessages` in `update.go` holds log messages of `resource-monitor` and `mqtt-gateway`. If such a message changes there, a working update is rolled back.
- The gateway directory is mounted at `/gateway`, but Docker resolves bind mounts on the host. Therefore Compose gets the host path as project directory, which also gives the project the same name as when it is started by hand.
- The image uses the Docker 28 client on purpose: newer clients refuse the older Docker versions that may run on the gateways.
- `settings.ini` is also read by `configparser` of Python, which escapes `%` as `%%`.