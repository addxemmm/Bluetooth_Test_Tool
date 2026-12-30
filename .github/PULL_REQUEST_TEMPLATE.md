## Summary

<!-- Briefly describe what this PR changes and why. -->

## Type of Change

- [ ] Bug fix
- [ ] New feature / enhancement
- [ ] UI / UX improvement
- [ ] Docker / scripts / CI
- [ ] Documentation

## Verification

<!-- Describe how you verified these changes (unit tests, synthetic runners, and/or sanitized real-hardware notes). -->

- [ ] `make check` (`gofmt`, `go vet`, `go test -race -count=1 ./...`, `py_compile`, `bash -n`, `npm run build`)
- [ ] Tested against real Bluetooth hardware (optional; describe dongle/firmware without real MACs or private IPs)

## Checklist

- [ ] Go backend keeps zero third-party dependencies (`go.mod` unchanged or justified)
- [ ] New/changed test scenarios enforce bounded defaults, max caps, and confirmation flags for writes
- [ ] Updated relevant `docs/` files and `CHANGELOG.md` (if user-facing)
- [ ] No secrets, `.env` files, private LAN IPs, real MAC addresses, or `.pcap`/`.btsnoop` captures included
