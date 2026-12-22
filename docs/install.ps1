# Installs mado, or updates it. Your config.json and data are kept.
& {
  $ErrorActionPreference = 'Stop'
  $ProgressPreference = 'SilentlyContinue'
  [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
  [Console]::OutputEncoding = [Text.Encoding]::UTF8
  $arch = if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64' -or $env:PROCESSOR_ARCHITEW6432 -eq 'ARM64') { 'arm64' } else { 'amd64' }
  $from = if ($env:MADO_FROM) { $env:MADO_FROM } else { 'https://github.com/iiinno/mado/releases/latest/download' }
  $dir = if ($env:MADO_DIR) { $env:MADO_DIR } else { Join-Path $env:LOCALAPPDATA 'mado' }
  $file = "mado-windows-$arch.zip"
  $tmp = Join-Path ([IO.Path]::GetTempPath()) ('mado-' + [Guid]::NewGuid())
  New-Item -ItemType Directory $tmp | Out-Null
  try {
    Write-Host "Downloading $file ..."
    Invoke-WebRequest -UseBasicParsing "$from/$file" -OutFile (Join-Path $tmp $file)
    Invoke-WebRequest -UseBasicParsing "$from/SHA256SUMS" -OutFile (Join-Path $tmp 'SHA256SUMS')
    $want = (Select-String -Path (Join-Path $tmp 'SHA256SUMS') -Pattern ([regex]::Escape($file) + '$')).Line.Split(' ')[0]
    if ((Get-FileHash (Join-Path $tmp $file) -Algorithm SHA256).Hash -ne $want) { throw "SHA-256 mismatch: $file" }
    Expand-Archive (Join-Path $tmp $file) $tmp
    $bin = Join-Path $dir 'bin'
    New-Item -ItemType Directory -Force $bin | Out-Null
    # A running .exe cannot be overwritten. Move it aside; the next update deletes it.
    Get-ChildItem $bin -Filter '*.old' | Remove-Item -Force -ErrorAction SilentlyContinue
    Get-ChildItem $bin -Filter '*.exe' | ForEach-Object { Rename-Item $_.FullName ($_.Name + '.' + [Guid]::NewGuid().ToString('N') + '.old') }
    Copy-Item (Join-Path $tmp 'mado\*') $dir -Recurse -Force
  } finally {
    Remove-Item $tmp -Recurse -Force -ErrorAction SilentlyContinue
  }
  & (Join-Path $dir 'bin\mado.exe') setup
}
