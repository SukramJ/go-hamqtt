# Third-party notices

go-hamqtt is licensed under the MIT License (see [`LICENSE`](LICENSE)). Files
with portions of another project name it in their copyright line; the works are
listed under [Works with portions in this tree](#works-with-portions-in-this-tree),
and [docs/provenance.md](docs/provenance.md) states the rules.

## Dependencies

Both are of the same owner and under the MIT License, and neither brings a
further module:

- [go-ha-catalog](https://github.com/SukramJ/go-ha-catalog), module
  `sukramj.dev/go-ha-catalog`: Home Assistant's vocabulary. Its data are derived
  from Home Assistant Core and under the Apache License 2.0; its `NOTICE.md`
  says which.
- [go-mqtt](https://github.com/SukramJ/go-mqtt), module `sukramj.dev/go-mqtt`:
  the client that `publisher/gomqtt` adapts.

## Works with portions in this tree

### Home Assistant Core — Apache-2.0

Home Assistant Core, Copyright The Home Assistant Authors, Apache-2.0
([text](licenses/Apache-2.0.txt)).

- Source: <https://github.com/home-assistant/core>, read at 2026.12.2. Its
  licence file names no holder; its `pyproject.toml` names the authors.
- Portions: the topic validators with their texts and order
  (`discovery/core_values.go`); the discovery document's shared options and
  their checks (`discovery/document.go`); the expansion of abbreviated keys
  (`discovery/expand.go`); the checks of a sensor, a text, a device and a cover
  (`discovery/inspect.go`, `discovery/inspect_core.go`,
  `discovery/inspect_cover.go`); the key tables of the platforms
  (`discovery/gen_fields.go`, through go-ha-catalog); the form of a MAC address
  (`publisher/publisher.go`); values and cases in tests.

### probatio — MIT

probatio, Copyright 2026 Franck Nijhof, MIT ([text](licenses/probatio-MIT.txt)).

- Source: <https://github.com/frenck/probatio>, read at 0.13.0.
- Portions: values and cases in tests.

### mqtt-smarthome — MIT

mqtt-smarthome, Copyright 2014 Oliver Wagner, MIT
([text](licenses/mqtt-smarthome-MIT.txt)).

- Source: <https://github.com/mqtt-smarthome/mqtt-smarthome>, its `SPEC.md` at
  2.0.
- Portions: payload examples in a test. The topics and payloads of the
  convention are its wire format, which this module writes and reads.
