# Builds a static linux/amd64 binary for Unraid into dist/.
$env:GOOS = 'linux'; $env:GOARCH = 'amd64'; $env:CGO_ENABLED = '0'
New-Item -ItemType Directory -Force dist | Out-Null
go build -trimpath -ldflags "-s -w -X main.version=dev" -o dist/vitalsgpux-linux-amd64 .
if ($?) { Get-Item dist/vitalsgpux-linux-amd64 | Select-Object Name, Length }
Remove-Item Env:GOOS, Env:GOARCH, Env:CGO_ENABLED
