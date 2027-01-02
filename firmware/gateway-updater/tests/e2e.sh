#!/bin/bash
set -euo pipefail
image="$1"
updater_file="$(cd "$(dirname "$0")/../.." && pwd)/docker-compose.updater.yaml"
work="$(mktemp -d)"
gateway="$work/house"
chmod 755 "$work"

cleanup() {
  docker logs gateway-updater 2>&1 | tail -60
  docker rm --force gateway-updater-helper gateway-updater broker web house-service house-can > /dev/null 2>&1 || true
  docker network rm house_default > /dev/null 2>&1 || true
}
trap cleanup EXIT

compose() {
  local version="$1" command="$2" busybox="$3"
  cat << F
services:
  resource-monitor:
    container_name: house-service
    image: busybox:$busybox
    restart: unless-stopped
    init: true
    command: ["sh", "-c", "$command"]
    environment: ["MARKER=$version"]
    volumes: ["./resource-monitor/settings.ini:/settings.ini:ro"]
  can-service:
    container_name: house-can
    profiles: [can]
    image: busybox:1.37
    init: true
    command: ["sleep", "3600"]
  unused:
    profiles: [zigbee]
    image: busybox:1.37
F
}
works="grep -q deviceName /settings.ini && sleep 3600"

mkdir -p "$gateway/resource-monitor" "$work/www" "$work/broker"
echo "COMPOSE_PROFILES=can" > "$gateway/.env"
printf '[mqtt]\nhost = localhost\nport = 8883\nusername = user\npassword = secret\nbaseTopic = test/\n[rpi]\ndeviceName = house\n' > "$gateway/resource-monitor/settings.ini"
compose v1 "$works" 1.36 | tee "$gateway/docker-compose.yaml" > "$work/www/docker-compose.yaml"

openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj /CN=broker -addext subjectAltName=DNS:broker,DNS:localhost \
  -keyout "$work/broker/key.pem" -out "$work/broker/cert.pem" 2> /dev/null
chmod 644 "$work"/broker/*
printf 'listener 8883\ncertfile /mosquitto/config/cert.pem\nkeyfile /mosquitto/config/key.pem\nallow_anonymous true\n' > "$work/broker/mosquitto.conf"

docker run --detach --restart always --name broker --publish 127.0.0.1:8883:8883 -v "$work/broker:/mosquitto/config:ro" eclipse-mosquitto:2 > /dev/null
docker run --detach --restart always --name web --publish 127.0.0.1:8080:80 -v "$work/www:/www:ro" busybox:1.37 httpd -f -h /www > /dev/null
(cd "$gateway" && docker compose up --detach)

second_image="${image%:*}:second"
docker tag "$image" "$second_image"
updater_compose() {
  local version="$1" updater_image="$2" certificate="${3:-/ca.pem}" command="${4:-[]}"
  cat > "$work/updater.test.yaml" << F
services:
  gateway-updater:
    image: $updater_image
    pull_policy: never
    command: $command
    environment:
      - MARKER=$version
      - SSL_CERT_FILE=$certificate
      - CHECK_TIME=10s
      - SOURCE_URL=http://localhost:8080
    volumes:
      - $work/broker/cert.pem:/ca.pem:ro
F
  docker compose --project-directory "$gateway" --file "$updater_file" --file "$work/updater.test.yaml" config
}
updater_compose v1 "$image" | tee "$gateway/docker-compose.updater.yaml" > "$work/www/docker-compose.updater.yaml"
docker compose --file "$gateway/docker-compose.updater.yaml" up --detach

wait_for() {
  local seconds="$1"; shift
  local end=$((SECONDS + seconds))
  until "$@"; do
    [ "$SECONDS" -lt "$end" ] || { echo "timeout: $*"; exit 1; }
    sleep 1
  done
}
waiting_updates() { docker logs gateway-updater 2>&1 | grep -c 'next update at' || true; }
more_updates_than() { [ "$(waiting_updates)" -gt "$1" ]; }
topic() { docker exec broker mosquitto_sub -h localhost -p 8883 --cafile /mosquitto/config/cert.pem -t "$1" -C 1 -W 5; }
connected() { docker logs gateway-updater 2>&1 | grep 'connected to the broker' > /dev/null; }

update() {
  local expected_state="$1" expected_version="$2" before marker
  before="$(waiting_updates)"
  docker kill --signal HUP gateway-updater > /dev/null
  wait_for 90 more_updates_than "$before"
  topic test/house/gateway-updater/update | tee /dev/stderr | grep "\"state\":\"$expected_state\"" > /dev/null
  marker="$(docker inspect -f '{{.State.Status}} {{.Config.Env}}' house-service)"
  [[ "$marker" == "running "*"MARKER=$expected_version"* ]] || { echo "unexpected container: $marker"; exit 1; }
  echo "ok: $expected_state, running $expected_version"
}

wait_for 30 connected
[ "$(topic test/house/gateway-updater/status)" = online ]
topic homeassistant/sensor/gateway-updater_house/update/config

image_exists() { docker image inspect "busybox:$1" > /dev/null 2>&1; }

update current v1
topic test/house/gateway-updater/can-update | grep '"state":"current"'
[[ "$(docker exec gateway-updater gateway-updater can info relay-controller 5 2>&1)" == *"no such network interface"* ]]
image_exists 1.36
compose v2 "$works" 1.37 > "$work/www/docker-compose.yaml"
update updated v2
! image_exists 1.36 || { echo "the replaced image was not removed"; exit 1; }
can="$(docker inspect -f '{{.Id}}' house-can)"
compose v3 "echo broken; exit 1" 1.36 > "$work/www/docker-compose.yaml"
update "rolled back" v2
! image_exists 1.36 || { echo "the image of the failed version was not removed"; exit 1; }
image_exists 1.37
update "rolled back" v2
[ "$(docker inspect -f '{{.Id}}' house-can)" = "$can" ] || { echo "an unchanged service was replaced"; exit 1; }
[ -z "$(docker compose --project-name house ps --all --quiet unused 2> /dev/null)" ]

topic test/house/gateway-updater/self-update | grep '"state":"current"'

helper_exists() { docker inspect gateway-updater-helper > /dev/null 2>&1; }
helper_is_gone() { ! helper_exists; }
updater_version() { docker inspect -f '{{.Config.Env}}' gateway-updater | grep -o 'MARKER=[^] ]*' | cut -d= -f2; }
updater_runs() { [ "$(updater_version 2> /dev/null)" = "$1" ]; }
start_self_update() {
  docker kill --signal HUP gateway-updater > /dev/null
  wait_for 60 helper_exists
  docker logs --follow gateway-updater-helper 2>&1 | sed 's/^/helper: /' &
}
finish_self_update() {
  local expected_state="$1" expected_version="$2"
  wait_for 120 helper_is_gone
  topic test/house/gateway-updater/self-update | tee /dev/stderr | grep "\"state\":\"$expected_state\"" > /dev/null
  updater_runs "$expected_version" || { echo "unexpected updater: $(updater_version)"; exit 1; }
  wait_for 30 connected
  [ "$(topic test/house/gateway-updater/status)" = online ]
  echo "ok: the updater is $expected_state, running $expected_version"
}

updater_compose v2 "$second_image" > "$work/www/docker-compose.updater.yaml"
start_self_update
finish_self_update updated v2
docker image inspect "$image" > /dev/null

updater_compose v3 "$second_image" /ca.pem '["broken"]' > "$work/www/docker-compose.updater.yaml"
start_self_update
! docker image inspect "$image" > /dev/null 2>&1 || { echo "the image of the replaced updater was not removed"; exit 1; }
finish_self_update "rolled back" v2

updater_compose v4 "$second_image" /missing.pem > "$work/www/docker-compose.updater.yaml"
start_self_update
finish_self_update "rolled back" v2

updater_compose v5 "$second_image" > "$work/www/docker-compose.updater.yaml"
start_self_update
wait_for 60 updater_runs v5
helper_exists
echo "restarting Docker during the update"
sudo systemctl restart docker
helper_exists
finish_self_update updated v5

docker stop gateway-updater > /dev/null
[ "$(topic test/house/gateway-updater/status)" = offline ]
echo "all end-to-end tests passed"
