# resource-monitor

Python service that publishes Raspberry Pi status and sensor readings to MQTT. Usage and configuration are in [README.md](README.md); shared conventions are in the [root AGENTS.md](../../AGENTS.md).

## Commands

```sh
pipenv sync --dev
pipenv run python src/main.py
pipenv run python -m unittest discover -s tests
pipenv run pylint src
pipenv run autopep8 --in-place <file>
```

The unit tests cover only `mqtt_manager.py`. They need just the `paho-mqtt` package, so they also run on a development PC. The service itself needs Raspberry Pi hardware and libraries. If you could not try a change on a Pi, say so.

## Structure

- `main.py` reads `settings.ini`, creates the enabled sensors and runs two Timeloop jobs: `read_loop` every 5 seconds and `publish_loop` every 60 seconds.
- `rpi_status.py`, `bme280.py` and `ina219.py` each hold a class with `read()` and `publish()`. `read()` smooths values with `stat_util.smooth`, and `publish()` sends the smoothed value. CPU load is the exception: it is read directly when published.
- `tamper.py` is event driven: a GPIO edge wakes a thread that debounces the pin and publishes changes.
- `mqtt_manager.py` waits for the broker at startup, and paho reconnects after a lost connection. Messages published while offline are lost. Anything that is not published regularly therefore has to be registered with `addConnectListener`, which sends it after every connection.
- `mqtt_topics.py` holds the topic names, and `ha_discovery.py` the Home Assistant registration.

Modules import each other by plain name (`import mqtt_topics`), because `src/` is copied flat into the image. Keep it that way.

The code uses paho-mqtt 2 with the version 1 callback API, so callbacks take the old argument lists.

## Add a sensor

1. Create a class with `read()` and `publish()` in a new module. Take initial readings in the constructor, because smoothing needs a previous value.
2. Add its topics to `mqtt_topics.py` and a `register...` method to `ha_discovery.py`.
3. Add an on/off switch to `[sensors]` in `settings.ini.example`. `main.py` reads it without a default, so existing `settings.ini` files need it too, unless you add a fallback.
4. In `main.py`, create the sensor when enabled, pass its `register...` method to `addConnectListener`, and call the sensor from `read_loop` and `publish_loop`.
5. Install new dependencies with `pipenv install`, so that `Pipfile.lock` is updated: the image is built from the lock file.
6. Update the tables in the README.
