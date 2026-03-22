# Fingerprint Adapter

A cross-platform fingerprint authentication adapter that provides a unified HTTP/WebSocket API for web applications to interact with biometric devices. Designed to replace FlexCode for DigitalPersona U.are.U scanners and support multiple platforms.

## Features

- ✅ **Cross-platform architecture**: Linux (fprintd), Windows (WBF - future), macOS (Touch ID - future)
- ✅ **HTTP REST API**: Simple integration for web applications
- ✅ **WebSocket support**: Real-time progress updates during enrollment and verification
- ✅ **Server-Sent Events (SSE)**: Alternative streaming method for progress updates
- ✅ **Concurrent safe**: Properly handles concurrent requests with goroutines
- ✅ **No root required**: Runs in user session on Linux
- ✅ **Single binary**: Static compilation for easy deployment

## Supported Devices

### Linux
- DigitalPersona U.are.U 4000/4000B/4500 (Vendor ID: `05ba:000a`)
- Any device supported by [fprintd](https://www.freedesktop.org/wiki/Software/fprint/)

### Windows (Future)
- Devices supported by Windows Biometric Framework (WBF)

## Architecture

```
┌─────────────────┐
│   Web App       │  (JavaScript)
│  (Browser)      │
└────────┬────────┘
         │ HTTP/WebSocket
         │
┌────────▼────────┐
│  mktdp     │  (Go HTTP Server)
│   API Layer     │
└────────┬────────┘
         │
┌────────▼────────┐
│   Biometric     │  (Platform Abstraction)
│    Provider     │
└────────┬────────┘
         │
    ┌────┴─────┐
    │          │
┌───▼───┐  ┌──▼───────┐
│fprintd│  │   WBF    │  (Future)
│(Linux)│  │(Windows) │
└───┬───┘  └──────────┘
    │
┌───▼───┐
│ USB   │
│Device │
└───────┘
```

## Requirements

### Linux
- Fedora, Ubuntu, Debian, or other Linux distribution
- `fprintd` daemon running (`systemctl --user start fprintd`)
- DBus session bus available
- Device recognized by libfprint: `fprintd-list`

### Development
- Go 1.22 or later
- Access to a fingerprint scanner

## Installation

### From Source

```bash
# Clone repository
git clone https://github.com/mktdp/core.git
cd core

# Download dependencies
go mod download

# Build binary
go build -o mktdp ./cmd/mktdp

# Optional: Build static binary
CGO_ENABLED=0 go build -ldflags "-s -w" -o mktdp ./cmd/mktdp
```

### Run

```bash
# Start the adapter (defaults to 127.0.0.1:8080)
./mktdp

# Custom address
./mktdp -addr 127.0.0.1:9090

# Specify custom DBus address
./mktdp -dbus unix:path=/run/user/1000/bus

# Show help
./mktdp -h
```

## API Documentation

### Base URL
```
http://127.0.0.1:8080/api/v1
```

### Endpoints

#### Health Check
```http
GET /health
```

**Response:**
```json
{"status": "ok"}
```

---

#### Get Device Status
```http
GET /api/v1/status
```

**Response:**
```json
{
  "device_available": true,
  "device_path": "/net/reactivated/Fprint/Device/0",
  "scan_type": "swipe",
  "num_enroll_stages": 5,
  "in_progress": false,
  "current_op": ""
}
```

---

#### Enroll Fingerprint
```http
POST /api/v1/enroll
Content-Type: application/json

{
  "username": "alice",
  "finger": "right-index-finger"
}
```

**Finger options:**
- `left-thumb`, `left-index-finger`, `left-middle-finger`, `left-ring-finger`, `left-little-finger`
- `right-thumb`, `right-index-finger`, `right-middle-finger`, `right-ring-finger`, `right-little-finger`

**Response (SSE stream):**
```
data: {"username":"alice","finger":"right-index-finger","stage":1,"total":5,"status":"enroll-stage-passed","done":false,"timestamp":"2026-03-22T10:30:00Z"}

data: {"username":"alice","finger":"right-index-finger","stage":2,"total":5,"status":"enroll-stage-passed","done":false,"timestamp":"2026-03-22T10:30:02Z"}

...

data: {"username":"alice","finger":"right-index-finger","stage":5,"total":5,"status":"enroll-completed","done":true,"timestamp":"2026-03-22T10:30:10Z"}
```

---

#### Stop Enrollment
```http
POST /api/v1/enroll/stop
```

**Response:**
```json
{"stopped": true}
```

---

#### Verify Fingerprint
```http
POST /api/v1/verify
Content-Type: application/json

{
  "username": "alice"
}
```

**Response (SSE stream):**
```
data: {"username":"alice","status":"verify-match","verified":true,"done":true,"timestamp":"2026-03-22T10:35:00Z"}
```

**Verification statuses:**
- `verify-match`: Fingerprint matched
- `verify-no-match`: Fingerprint did not match
- `verify-retry-scan`: Scan quality issue, retry
- `verify-swipe-too-short`: Swipe too short
- `verify-finger-not-centered`: Finger not centered

---

#### Stop Verification
```http
POST /api/v1/verify/stop
```

---

#### List Enrolled Fingers
```http
GET /api/v1/fingers/{username}
```

**Response:**
```json
{
  "username": "alice",
  "fingers": ["right-index-finger", "left-thumb"]
}
```

---

#### Delete Enrolled Finger
```http
DELETE /api/v1/fingers/{username}/{finger}
```

**Response:**
```json
{"deleted": true}
```

---

#### Get Device Information
```http
GET /api/v1/device/info
```

**Response:**
```json
{
  "device_path": "/net/reactivated/Fprint/Device/0",
  "name": "Digital Persona U.are.U 4000/4000B",
  "scan-type": "swipe",
  "num-enroll-stages": 5,
  "finger-present": false,
  "finger-needed": false
}
```

---

### WebSocket Endpoints

#### Enroll via WebSocket
```
WS ws://127.0.0.1:8080/api/v1/ws/enroll
```

**Send:**
```json
{"username": "alice", "finger": "right-index-finger"}
```

**Receive (multiple messages):**
```json
{"username":"alice","finger":"right-index-finger","stage":1,"total":5,"status":"enroll-stage-passed","done":false}
{"username":"alice","finger":"right-index-finger","stage":2,"total":5,"status":"enroll-stage-passed","done":false}
...
{"username":"alice","finger":"right-index-finger","stage":5,"total":5,"status":"enroll-completed","done":true}
```

#### Verify via WebSocket
```
WS ws://127.0.0.1:8080/api/v1/ws/verify
```

**Send:**
```json
{"username": "alice"}
```

**Receive:**
```json
{"username":"alice","status":"verify-match","verified":true,"done":true}
```

## Web Integration Examples

### JavaScript (Fetch + SSE)

#### Enrollment
```javascript
const eventSource = new EventSource('http://127.0.0.1:8080/api/v1/status');
// Note: POST enrollment requires fetch with streaming

async function enrollFingerprint(username, finger) {
  const response = await fetch('http://127.0.0.1:8080/api/v1/enroll', {
    method: 'POST',
    headers: {'Content-Type': 'application/json'},
    body: JSON.stringify({username, finger})
  });

  const reader = response.body.getReader();
  const decoder = new TextDecoder();

  while (true) {
    const {done, value} = await reader.read();
    if (done) break;

    const chunk = decoder.decode(value);
    const lines = chunk.split('\n\n');

    for (const line of lines) {
      if (line.startsWith('data: ')) {
        const data = JSON.parse(line.substring(6));
        console.log('Progress:', data);

        if (data.done) {
          console.log('Enrollment complete!');
          return;
        }
      }
    }
  }
}

// Usage
enrollFingerprint('alice', 'right-index-finger');
```

#### Verification
```javascript
async function verifyFingerprint(username) {
  const response = await fetch('http://127.0.0.1:8080/api/v1/verify', {
    method: 'POST',
    headers: {'Content-Type': 'application/json'},
    body: JSON.stringify({username})
  });

  const reader = response.body.getReader();
  const decoder = new TextDecoder();

  while (true) {
    const {done, value} = await reader.read();
    if (done) break;

    const chunk = decoder.decode(value);
    const lines = chunk.split('\n\n');

    for (const line of lines) {
      if (line.startsWith('data: ')) {
        const data = JSON.parse(line.substring(6));

        if (data.done) {
          console.log('Verified:', data.verified);
          return data.verified;
        }
      }
    }
  }
}

// Usage
const verified = await verifyFingerprint('alice');
```

### JavaScript (WebSocket)

```javascript
function enrollViaWebSocket(username, finger) {
  return new Promise((resolve, reject) => {
    const ws = new WebSocket('ws://127.0.0.1:8080/api/v1/ws/enroll');

    ws.onopen = () => {
      ws.send(JSON.stringify({username, finger}));
    };

    ws.onmessage = (event) => {
      const data = JSON.parse(event.data);
      console.log('Progress:', data);

      if (data.done) {
        ws.close();
        resolve(data);
      }
    };

    ws.onerror = (error) => {
      reject(error);
    };
  });
}

// Usage
enrollViaWebSocket('alice', 'right-index-finger')
  .then(result => console.log('Complete:', result))
  .catch(err => console.error('Error:', err));
```

## Troubleshooting

### DBus Connection Failed
```
Failed to initialize biometric provider: failed to connect to session bus
```

**Solution:**
- Verify DBus session is running: `echo $DBUS_SESSION_BUS_ADDRESS`
- Start fprintd: `systemctl --user start fprintd`
- Check fprintd status: `systemctl --user status fprintd`

### Device Not Found
```
failed to get default device: ... (is fprintd running?)
```

**Solution:**
- List devices: `fprintd-list`
- Verify device in lsusb: `lsusb | grep 05ba:000a`
- Restart fprintd: `systemctl --user restart fprintd`

### Permission Denied
```
Failed to claim device
```

**Solution:**
- Don't run as root - use your user session
- Ensure user is in the correct group (varies by distro)
- Let fprintd manage device claiming

### Operation Already in Progress
```
{"error": "operation already in progress"}
```

The adapter only supports one operation at a time. Stop the current operation before starting a new one.

## Development

### Project Structure
```
mktdp/
├── cmd/
│   └── mktdp/
│       └── main.go           # Entry point
├── internal/
│   ├── api/
│   │   └── server.go         # HTTP/WebSocket handlers
│   ├── biometric/
│   │   ├── provider.go       # Platform abstraction interface
│   │   ├── linux.go          # Linux/fprintd implementation
│   │   └── windows.go        # Windows/WBF (future)
│   └── models/
│       └── types.go          # Shared data structures
├── go.mod
├── go.sum
└── README.md
```

### Adding Windows Support

To implement Windows support, create `internal/biometric/windows.go`:

```go
// +build windows

package biometric

import (
  "context"
  "github.com/mktdp/core/internal/models"
)

type windowsProvider struct {
  // Windows Biometric Framework integration
}

func newWindowsProvider(cfg *Config) (BiometricProvider, error) {
  // Implement using syscalls to WBF APIs
  // WinBioOpenSession, WinBioEnrollBegin, etc.
}
```

### Testing

```bash
# Run tests
go test ./...

# Test with fprintd
fprintd-enroll alice

# Test enrollment via API
curl -X POST http://127.0.0.1:8080/api/v1/enroll \
  -H "Content-Type: application/json" \
  -d '{"username":"alice","finger":"right-index-finger"}'
```

## Security Considerations

1. **Local-only by default**: Binds to `127.0.0.1` to prevent network exposure
2. **No credential storage**: Fingerprint data managed by OS (fprintd on Linux)
3. **User session**: Runs in user context, no root privileges
4. **CORS**: Configure `CheckOrigin` in production for your web app's domain

## License

MIT License - see LICENSE file for details

## Contributing

Contributions welcome! Please open an issue or PR.

## Roadmap

- [x] Linux/fprintd support
- [x] HTTP REST API
- [x] WebSocket support
- [ ] Windows Biometric Framework support
- [ ] macOS Touch ID support
- [ ] Configuration file support
- [ ] TLS/HTTPS support
- [ ] Authentication/authorization layer
- [ ] Multi-device support
- [ ] Packaging (systemd service, installers)

## References

- [fprintd Documentation](https://www.freedesktop.org/wiki/Software/fprint/fprintd/)
- [Windows Biometric Framework](https://docs.microsoft.com/en-us/windows/win32/secbiomet/biometric-service-api-portal)
- [DigitalPersona SDK](https://www.digitalpersona.com/)
