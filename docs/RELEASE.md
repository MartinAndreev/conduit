# Releasing Conduit

Conduit ships multi-platform desktop (`Conduit.app`, `Conduit.exe`, `conduit-gui`) and CLI/daemon (`conduit`) binaries via [`.github/workflows/release.yml`](../.github/workflows/release.yml).

## Cutting a Release

Push a semver tag (`vX.Y.Z`) or trigger **Actions → Release → Run workflow**:

```bash
git tag v0.1.0
git push origin v0.1.0
```

GitHub Actions builds a fresh production frontend bundle once and packages:

| Platform | Artifacts |
|---|---|
| macOS Apple Silicon (`arm64`) | `Conduit-<ver>-darwin-arm64.dmg`, `.zip`, `conduit-cli-<ver>-darwin-arm64.tar.gz` |
| macOS Intel (`amd64`) | `Conduit-<ver>-darwin-amd64.dmg`, `.zip`, `conduit-cli-<ver>-darwin-amd64.tar.gz` |
| Windows (`amd64`) | `Conduit-<ver>-windows-amd64.zip` (`conduit-gui.exe` + `conduit.exe`) |
| Linux (`amd64`) | `Conduit-<ver>-linux-amd64.tar.gz` (`conduit-gui` + `conduit` + `.desktop`) |
| Checksums | `SHA256SUMS.txt` |

## Code Signing & Apple Notarization (Optional)

The release pipeline **works out of the box without any paid certificates** using ad-hoc signing (`codesign --sign -`) on macOS. End users on unsigned builds can bypass Gatekeeper once with:

```bash
xattr -cr /Applications/Conduit.app
```

When you are ready for zero-warning public macOS distribution (Apple Developer Program, $99/yr), add these GitHub repository secrets and the workflow will automatically sign with Hardened Runtime and notarize every `.dmg`:

| Secret | Description |
|---|---|
| `APPLE_CERT_P12_BASE64` | Base64-encoded **Developer ID Application** `.p12` certificate (`base64 -i cert.p12 \| pbcopy`) |
| `APPLE_CERT_PASSWORD` | Export password for the `.p12` file |
| `APPLE_SIGN_IDENTITY` | Exact identity string, e.g. `Developer ID Application: Your Name (TEAMID)` |
| `APPLE_ID` | Apple ID email used for `notarytool` |
| `APPLE_TEAM_ID` | 10-character Apple Developer Team ID |
| `APPLE_APP_SPECIFIC_PASSWORD` | App-Specific Password generated at `appleid.apple.com` |
