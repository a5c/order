# Kopia

Order v0.2 shells out to Kopia [0.23.1](https://github.com/kopia/kopia/releases/tag/v0.23.1).

Kopia is licensed under the Apache License, Version 2.0. The license text is in `LICENSE` in this directory and is shipped next to `kopia.exe` in the Windows archive as `KOPIA-LICENSE.txt`.

Release checksums:

- `kopia-0.23.1-linux-x64.tar.gz` SHA-256 `416d0f84a3dbb321a8b2d8f0997b1a0a6e915babe79ee76fa6e4d2bd1e1c5178`
- `kopia-0.23.1-windows-x64.zip` SHA-256 `f0369d9657dbe47a1b8b6ff4e308c5958a4813b405d4e32ae9d81b3f2b3d8251`

The binaries are not committed. `make check` downloads the Linux build. The Windows zip for a release downloads `kopia.exe` from the same tag.
