package monitor

// Fixed scripts contain no interpolated paths, host data or user input. Each
// section fails independently, so missing GPU tools do not hide CPU or memory.
const endMetricsScript = "printf '__NETDOG_END__\\n'\n"

const linuxMetricsScript = `export LC_ALL=C
printf '__NETDOG_HOST__\n'; hostname 2>/dev/null
printf '__NETDOG_CPU__\n'; head -n 1 /proc/stat 2>/dev/null
printf '__NETDOG_MEM__\n'; cat /proc/meminfo 2>/dev/null
printf '__NETDOG_DISK__\n'; df -lPk -x tmpfs -x devtmpfs -x squashfs 2>/dev/null
printf '__NETDOG_NET__\n'; cat /proc/net/dev 2>/dev/null
printf '__NETDOG_IO__\n'
for d in /sys/block/*; do
  [ -r "$d/stat" ] || continue
  n=${d##*/}
  case "$n" in loop*|ram*|zram*) continue;; esac
  printf '%s ' "$n"; cat "$d/stat" 2>/dev/null
done
`

const linuxScript = linuxMetricsScript + `printf '__NETDOG_GPU__\n'
if command -v nvidia-smi >/dev/null 2>&1; then
  nvidia-smi --query-gpu=name,utilization.gpu,memory.used,memory.total,temperature.gpu --format=csv,noheader,nounits 2>/dev/null
fi
printf '__NETDOG_DRM__\n'
for d in /sys/class/drm/card[0-9]*/device; do
  [ -r "$d/gpu_busy_percent" ] || continue
  n=${d%/device}; n=${n##*/}
  index=${n#card}
  case "$index" in ''|*[!0-9]*) continue;; esac
  printf '%s|' "$n"
  cat "$d/gpu_busy_percent" 2>/dev/null | tr -d '\n'
  printf '|'; cat "$d/mem_info_vram_used" 2>/dev/null | tr -d '\n'
  printf '|'; cat "$d/mem_info_vram_total" 2>/dev/null | tr -d '\n'
  printf '\n'
done
` + endMetricsScript

const darwinMetricsScript = `export LC_ALL=C
printf '__NETDOG_HOST__\n'; hostname 2>/dev/null
printf '__NETDOG_CPU__\n'; /usr/bin/top -l 2 -s 1 -n 0 2>/dev/null
printf '__NETDOG_TOTAL__\n'; /usr/sbin/sysctl -n hw.memsize 2>/dev/null
printf '__NETDOG_MEM__\n'; /usr/bin/vm_stat 2>/dev/null
printf '__NETDOG_DISK__\n'; /bin/df -lPk 2>/dev/null
printf '__NETDOG_NET__\n'; /usr/sbin/netstat -ibn 2>/dev/null
printf '__NETDOG_IO__\n'; /usr/sbin/ioreg -r -c IOBlockStorageDriver -l -w0 -d1 2>/dev/null
`

const darwinScript = darwinMetricsScript + `printf '__NETDOG_GPU__\n'; /usr/sbin/ioreg -r -c IOAccelerator -l -w0 -d1 2>/dev/null
` + endMetricsScript

const windowsScript = `
$ErrorActionPreference = 'SilentlyContinue'
$ProgressPreference = 'SilentlyContinue'
[Console]::OutputEncoding = New-Object System.Text.UTF8Encoding($false)
[System.Threading.Thread]::CurrentThread.CurrentCulture = [System.Globalization.CultureInfo]::InvariantCulture
$os = Get-CimInstance Win32_OperatingSystem
$cpu = Get-CimInstance Win32_PerfRawData_PerfOS_Processor -Filter "Name='_Total'"
$net = @(Get-CimInstance Win32_PerfRawData_Tcpip_NetworkInterface | ForEach-Object {
 @{name=$_.Name; received=[uint64]$_.BytesReceivedPersec; sent=[uint64]$_.BytesSentPersec}
})
$disks = @(Get-CimInstance Win32_LogicalDisk -Filter 'DriveType=3' | ForEach-Object {
 @{name=$_.DeviceID; total=[uint64]$_.Size; used=([uint64]$_.Size - [uint64]$_.FreeSpace)}
})
$io = @(Get-CimInstance Win32_PerfFormattedData_PerfDisk_PhysicalDisk | Where-Object Name -ne '_Total' | ForEach-Object {
 @{name=$_.Name; read=[double]$_.DiskReadBytesPersec; write=[double]$_.DiskWriteBytesPersec}
})
$gpu = @()
$video = @()
$engines = @()
if (-not $skipGPU) {
 if (Get-Command nvidia-smi -ErrorAction SilentlyContinue) {
  $gpu = @(nvidia-smi --query-gpu=name,utilization.gpu,memory.used,memory.total,temperature.gpu --format=csv,noheader,nounits 2>$null)
 }
 $video = @(Get-CimInstance Win32_VideoController | ForEach-Object { $_.Name })
 $engines = @(Get-CimInstance Win32_PerfFormattedData_GPUPerformanceCounters_GPUEngine | ForEach-Object {
  @{name=$_.Name; usage=[double]$_.UtilizationPercentage}
 })
}
@{hostname=$env:COMPUTERNAME; total=([uint64]$os.TotalVisibleMemorySize*1024);
 available=([uint64]$os.FreePhysicalMemory*1024); cpuIdle=$cpu.PercentProcessorTime;
 cpuTotal=$cpu.Timestamp_Sys100NS; network=$net; disks=$disks; io=$io;
 nvidia=$gpu; video=$video; engines=$engines} | ConvertTo-Json -Depth 5 -Compress
`
