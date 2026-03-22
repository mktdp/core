# Quick Start Guide

Get your mktdp up and running in 5 minutes.

## Prerequisites

1. **Fingerprint scanner connected** (DigitalPersona U.are.U 4000/4000B/4500 or compatible)
2. **fprintd installed and running** (Linux only)
3. **Go 1.22+** for building from source

## Verify fprintd Setup (Linux)

```bash
# Check if fprintd is installed
fprintd-list

# If not installed (Fedora/RHEL)
sudo dnf install fprintd

# If not installed (Ubuntu/Debian)
sudo apt install fprintd

# Check device detection
lsusb | grep 05ba:000a

# Test enrollment manually
fprintd-enroll $USER
```

## Build and Run

```bash
# Clone or navigate to project directory
cd mktdp

# Download dependencies
go mod download

# Build the adapter
make build

# Run the adapter
./build/mktdp
```

You should see:

```
Fingerprint Adapter v0.1.0
Platform: linux/amd64
------------------------------------------
✓ Biometric provider initialized
✓ Device detected: /net/reactivated/Fprint/Device/0
  Scan type: swipe
  Enroll stages: 5
------------------------------------------
API server listening on http://127.0.0.1:8080
```

## Test the API

Open a new terminal and test:

```bash
# Check health
curl http://127.0.0.1:8080/health

# Get device status
curl http://127.0.0.1:8080/api/v1/status | jq
```

## Try the Demo Web Interface

1. Open [examples/demo.html](examples/demo.html) in your browser
2. The page should show "Device Online"
3. Try enrolling a fingerprint:
   - Enter username: `alice`
   - Select finger: `Right Index Finger`
   - Click "Start Enrollment"
   - Follow the on-screen prompts to scan your finger 5 times
4. After enrollment, try verification:
   - Enter the same username
   - Click "Start Verification"
   - Scan your enrolled finger

## Basic Usage from JavaScript

```javascript
// Include the client library
const client = new FingerprintClient('http://127.0.0.1:8080');

// Enroll
await client.enrollSSE('alice', 'right-index-finger', (progress) => {
  console.log(`Stage ${progress.stage}/${progress.total}`);
});

// Verify
const verified = await client.verifySSE('alice', (progress) => {
  console.log('Status:', progress.status);
});

console.log('Verified:', verified);
```

## Install as System Service (Optional)

```bash
# Build and install
make install

# Install systemd service
make install-service

# Enable and start service
systemctl --user enable mktdp
systemctl --user start mktdp

# Check status
systemctl --user status mktdp

# View logs
journalctl --user -u mktdp -f
```

## Troubleshooting

### "Failed to connect to session bus"

Make sure fprintd is running:
```bash
systemctl --user start fprintd
systemctl --user status fprintd
```

### "Failed to get default device"

Check that your fingerprint scanner is recognized:
```bash
fprintd-list
lsusb | grep -i finger
```

### "Device not found"

Reconnect the USB device and restart fprintd:
```bash
systemctl --user restart fprintd
```

### Port Already in Use

Start on a different port:
```bash
./build/mktdp -addr 127.0.0.1:9090
```

## Next Steps

- Read the full [README.md](README.md) for complete documentation
- Check [examples/demo.html](examples/demo.html) for web integration examples
- Review [examples/client.js](examples/client.js) for the JavaScript client library
- Run [scripts/test.sh](scripts/test.sh) for automated API testing

## Common Commands

```bash
# Build
make build

# Run in development mode
make run-dev

# Run tests
make test

# Format code
make fmt

# Clean build artifacts
make clean

# Show all commands
make help
```

## API Endpoints Reference

| Method   | Endpoint                          | Description                     |
| -------- | --------------------------------- | ------------------------------- |
| `GET`    | `/health`                         | Health check                    |
| `GET`    | `/api/v1/status`                  | Device status                   |
| `POST`   | `/api/v1/enroll`                  | Start enrollment (SSE stream)   |
| `POST`   | `/api/v1/enroll/stop`             | Stop enrollment                 |
| `POST`   | `/api/v1/verify`                  | Start verification (SSE stream) |
| `POST`   | `/api/v1/verify/stop`             | Stop verification               |
| `GET`    | `/api/v1/fingers/{user}`          | List enrolled fingers           |
| `DELETE` | `/api/v1/fingers/{user}/{finger}` | Delete enrolled finger          |
| `GET`    | `/api/v1/device/info`             | Device information              |
| `WS`     | `/api/v1/ws/enroll`               | Enroll via WebSocket            |
| `WS`     | `/api/v1/ws/verify`               | Verify via WebSocket            |

## Support

If you encounter issues:

1. Check the troubleshooting section above
2. Review logs: `journalctl --user -u mktdp`
3. Test fprintd directly: `fprintd-enroll $USER`
4. Open an issue on GitHub with logs and system info

---

**Happy fingerprinting! 👆**
