# AirGradient receiver

The Go server accepts `POST /sensors/airgradient/{chipID}` and writes the
measurements to InfluxDB 2.x. Build it from this directory with Go 1.27.5 or later.

```sh
go build -o airgradient-server .
./airgradient-server
```

On Windows, build with `go build -o airgradient-server.exe .` and run
`.\airgradient-server.exe`.

Run the binary with this directory as its working directory. Reuse the previous
`.env` and `data/store.json`, or copy `.env.example` to `.env` and fill in the
InfluxDB settings. Environment variables take precedence over `.env`.

The binary defaults to listening on port `4000`, like the Node server. The
3.7 sketch sends to port `9955`. Use `PORT=9955` for direct connections, or
preserve the existing proxy or container port mapping on the host.

Approve devices in `data/store.json` in the running server's working directory.
Keep existing entries and set the sensor's entry to `true`. For example:

```json
{
    "429fd": true
}
```

The server reads the file on each request. It records new IDs as `false` and
returns `403 Device not allowed` until an operator approves the ID. A successful
InfluxDB write returns `200 OK` with the body `ok`. The process logs rejected
devices, invalid measurements, InfluxDB failures, and successful writes to stderr.
The 3.7 sketch always sends `wifi` and `atmp`. The receiver stores the other
measurement fields when present and leaves missing readings absent in InfluxDB.
