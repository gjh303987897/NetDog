# Process plugins

Netcatty plugins are separate processes. They run outside the UI process and
speak one JSON object per line over stdin/stdout.

## Install

Create a directory under the user data `plugins/` directory (shown by the MyGo
user-data path) with a `plugin.json`:

```json
{
  "id": "sample",
  "name": "Sample plugin",
  "version": "1.0.0",
  "description": "Adds a sample command",
  "command": "run.sh",
  "enabled": true
}
```

Relative commands resolve inside the plugin directory. The command must be
executable. Enable and start it from the Plugins page.

## Protocol

Host request:

```json
{"type":"request","id":1,"method":"ping","params":{}}
```

Plugin response:

```json
{"type":"response","id":1,"result":{"ok":true}}
```

An error uses `"error":"message"` instead of `result`. Responses are correlated
by `id`; stdout must contain only JSON lines. Write human-readable logs to
stderr, which appears on the plugin page.
