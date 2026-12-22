# scrcpy's server

`server.jar` is `scrcpy-server-v5.1`, as released at
https://github.com/Genymobile/scrcpy/releases/tag/v5.1, by Genymobile and Romain Vimont, under the
Apache License 2.0 (`LICENSE`).

SHA-256: `7adb82c9634e015df3b34d7eef44a2a0fde4cd2a5d302a886e438e47f15c1739`

Nexus copies it to a phone to get its screen as video and to pass on touches. Its protocol changes
from version to version: to update it, change `serverVersion` in `../film.go`, read its
`doc/develop.md`, and run the phone tests with a real phone.
