# Verify a download

The Windows installer and executables and the Linux packages are not signed, and the ad hoc
signature of the macOS application names nobody. Each
[release](https://github.com/retyc/retyc-desktop/releases) has a checksum file,
`retyc-desktop_sha256_checksums.txt`: download it next to your file.

It shows that the download is complete and is the file of the release. It is not signed for now,
so it does not prove who published the release: download both from GitHub only.

Windows (PowerShell), must print `True`:

```powershell
$file = "retyc-desktop-windows-amd64.msi"
$line = Select-String -Path retyc-desktop_sha256_checksums.txt -SimpleMatch "  $file"
(Get-FileHash $file -Algorithm SHA256).Hash -eq $line.Line.Split(" ")[0]
```

macOS, must print `retyc-desktop-macos-universal.dmg: OK`:

```bash
grep '  retyc-desktop-macos-universal.dmg$' retyc-desktop_sha256_checksums.txt | shasum -a 256 -c -
```

Linux, must print the name of the file followed by `OK`:

```bash
file=retyc-desktop-linux-amd64.deb   # or -arm64, or .rpm
grep "  $file$" retyc-desktop_sha256_checksums.txt | sha256sum -c -
```

Do not open a file that fails the check.
