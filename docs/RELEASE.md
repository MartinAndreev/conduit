# Releasing Conduit

Conduit ships multi-platform desktop (`Conduit.app`, `Conduit.exe`, `conduit-gui`) and CLI/daemon (`conduit`) binaries via [`.github/workflows/release.yml`](../.github/workflows/release.yml).

## Cutting a Release

Push a semver tag (`vX.Y.Z`) or trigger **Actions → Release → Run workflow**:

```bash
git tag v0.8.0
git push origin v0.8.0
```

Merge the release note in `website/src/content/releases/` first, with GIFs of what is new. See
[the website](../website/README.md#screenshots-and-clips) for how to record them.

### The "What is new" dialog

After an update Conduit shows the most important changes once, with the same GIFs as the post. For a version with news:

1. Copy the file of the last version in
   [`features/updates/news/`](../internal/presentation/gui/frontend/src/features/updates/news/) to `vX-Y-Z.ts`, and
   change the version, the clips from `website/public/media/vX-Y-Z/` and the texts in English and Bulgarian. Two to five
   items are enough.
2. In `index.ts` there, put the new file in `news`, add the version before it to `earlierNews`, and delete its file, so
   that the app has the clips of one version only.

The build fails when a clip is missing. The tests fail when a text is empty, the clips are over 3 MB together, or there is
no post for a link. Leave these files as they are for a version without news: people who have seen the last ones see
nothing.

GitHub Actions builds a fresh production frontend bundle once and packages:

| Platform | Artifacts |
|---|---|
| macOS Apple Silicon (`arm64`) | `Conduit-<ver>-darwin-arm64.dmg`, `.zip`, `conduit-cli-<ver>-darwin-arm64.tar.gz` |
| macOS Intel (`amd64`) | `Conduit-<ver>-darwin-amd64.dmg`, `.zip`, `conduit-cli-<ver>-darwin-amd64.tar.gz` |
| Windows (`amd64`) | `Conduit-<ver>-windows-amd64-setup.exe`, `.zip` (`conduit-gui.exe` + `conduit.exe`) |
| Linux (`amd64`) | `Conduit-<ver>-linux-amd64.tar.gz` (`conduit-gui` + `conduit` + `.desktop`) |
| Checksums | `SHA256SUMS.txt` |

A pushed tag publishes at once. To look at the files first, use **Run workflow** with **draft** on. Don't create the
release by hand on GitHub: that also pushes the tag, and the release stays without files if a build fails.

Every archive has `LICENSE.md` and `THIRD_PARTY_NOTICES.txt`, which `scripts/third-party-notices.mjs` collects from the
Go modules and npm packages in the build. The version goes into `conduit --version` and the daemon status through
`internal/buildinfo`.

A pull request that changes the release workflow or its scripts builds all platforms without publishing.

Installed apps update themselves from these releases (`internal/updates`). They look for the names of the files above,
the version in the tag, the checksums, the folders inside the archives and the bundle id `io.conduit.desktop`. If one of
these changes, the copies that people have can't update any more. Only a release that is neither a draft nor a
pre-release is offered.

A build without a version (`scripts/package-macos-app.sh` without `--version`) is `Conduit Dev.app` with its own bundle
id, so Spotlight and the Dock don't open it in place of the installed Conduit. Both use the data in `~/.conduit`.

The Windows installer is [`scripts/windows/installer.iss`](../scripts/windows/installer.iss), for Inno Setup. It installs for
one user without an administrator, so that Conduit can still update itself from the `.zip`. The release build installs,
opens and removes it on a real Windows. `scripts/windows/resources.ps1` gives the programs their icon and version.

The Windows files are not signed, so SmartScreen and antivirus programs may warn or block a new version. Report a wrong
detection to the maker of the antivirus program.

The window of the macOS disk image is described in [`scripts/dmg/README.md`](../scripts/dmg/README.md).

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
