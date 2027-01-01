# Starts the built Windows app on a CI runner, opens a folder of made-up photos
# through the keyboard, as a person would, and takes pictures of the screen.
#
# The interface tests draw the window in Chromium with a stand-in backend, so
# only this shows that the packaged app starts on Windows, that its web view
# draws the page, that the native folder dialog works and that a real folder is
# read. The web view does not let a test drive it (Wails clears the variable that
# would), so the keys go to the window and the log says what happened.
#
# All of the app's data goes to a folder of its own (CULLSNAP_DATA_DIR).
param(
    [Parameter(Mandatory)] [string] $App,
    [Parameter(Mandatory)] [string] $Out
)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Drawing, System.Windows.Forms

$work = Join-Path ([IO.Path]::GetTempPath()) "cullsnap-smoke-$PID"
$shoot = Join-Path $work 'cullsnap-smoke-shoot'
New-Item -ItemType Directory -Force $shoot, $Out | Out-Null

$colours = 'SteelBlue', 'SeaGreen', 'Goldenrod', 'IndianRed', 'SlateBlue', 'Teal'
for ($i = 0; $i -lt $colours.Count; $i++) {
    $picture = [Drawing.Bitmap]::new(1200, 800)
    $pen = [Drawing.Graphics]::FromImage($picture)
    $pen.Clear([Drawing.Color]::FromName($colours[$i]))
    $pen.FillEllipse([Drawing.Brushes]::White, 100 + 130 * $i, 250, 300, 300)
    $pen.Dispose()
    $picture.Save((Join-Path $shoot ("smoke-{0}.jpg" -f ($i + 1))), [Drawing.Imaging.ImageFormat]::Jpeg)
    $picture.Dispose()
}

Add-Type -Namespace Smoke -Name User32 -MemberDefinition @'
[DllImport("user32.dll")] public static extern System.IntPtr GetForegroundWindow();
[DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern int GetWindowText(System.IntPtr window, System.Text.StringBuilder text, int length);
[DllImport("user32.dll")] public static extern uint GetWindowThreadProcessId(System.IntPtr window, out uint process);
'@

function Get-FrontTitle {
    $title = [Text.StringBuilder]::new(256)
    [void][Smoke.User32]::GetWindowText([Smoke.User32]::GetForegroundWindow(), $title, $title.Capacity)
    $title.ToString()
}

# Whether the app's folder dialog is in front. Another program's window can come to
# the front on a runner, and keys typed into it would go nowhere near CullSnap.
function Test-DialogInFront {
    $front = [Smoke.User32]::GetForegroundWindow()
    $owner = [uint32]0
    [void][Smoke.User32]::GetWindowThreadProcessId($front, [ref] $owner)
    $front -ne $main -and $owner -eq $process.Id
}

function Save-Screen([string] $name) {
    $area = [Windows.Forms.Screen]::PrimaryScreen.Bounds
    $picture = [Drawing.Bitmap]::new($area.Width, $area.Height)
    $pen = [Drawing.Graphics]::FromImage($picture)
    $pen.CopyFromScreen($area.Location, [Drawing.Point]::Empty, $area.Size)
    $pen.Dispose()
    $picture.Save((Join-Path $Out "$name.png"), [Drawing.Imaging.ImageFormat]::Png)
    $picture.Dispose()
}

# How many of the made-up photos' colours can be seen in a saved picture of the
# screen. It tells a drawn grid or photo from a blank or broken page, which
# nothing in the log would.
function Measure-Colours([string] $name) {
    $picture = [Drawing.Bitmap]::new((Join-Path $Out "$name.png"))
    $wanted = @($colours | ForEach-Object { [Drawing.Color]::FromName($_) })
    $seen = [int[]]::new($wanted.Count)
    for ($y = 0; $y -lt $picture.Height; $y += 4) {
        for ($x = 0; $x -lt $picture.Width; $x += 4) {
            $pixel = $picture.GetPixel($x, $y)
            for ($i = 0; $i -lt $wanted.Count; $i++) {
                $c = $wanted[$i]
                if ([Math]::Abs($pixel.R - $c.R) -le 20 -and [Math]::Abs($pixel.G - $c.G) -le 20 -and
                    [Math]::Abs($pixel.B - $c.B) -le 20) { $seen[$i]++ }
            }
        }
    }
    Write-Host "::notice::$name, $($picture.Width)x$($picture.Height): sampled pixels of each colour: $($seen -join ', ')"
    $picture.Dispose()
    @($seen | Where-Object { $_ -ge 50 }).Count
}

function Get-Log {
    $file = Get-ChildItem $env:CULLSNAP_DATA_DIR -Recurse -Filter cullsnap.log -ErrorAction SilentlyContinue |
        Select-Object -First 1
    if ($file) { Get-Content $file.FullName -Raw } else { '' }
}

# Waits for a condition, and says what it waited for when it does not come.
function Wait-Until([string] $what, [int] $seconds, [scriptblock] $done) {
    $end = (Get-Date).AddSeconds($seconds)
    while (-not (& $done)) {
        if ($process.HasExited) { throw "CullSnap ended while waiting for $what" }
        if ((Get-Date) -gt $end) { throw "Timed out waiting for $what" }
        Start-Sleep -Milliseconds 500
    }
}

$env:CULLSNAP_DATA_DIR = Join-Path $work 'data'
New-Item -ItemType Directory -Force $env:CULLSNAP_DATA_DIR | Out-Null
$shell = New-Object -ComObject WScript.Shell
$process = Start-Process $App -PassThru
try {
    Wait-Until 'the window' 120 { $process.Refresh(); $process.MainWindowHandle -ne 0 }
    Start-Sleep -Seconds 15
    if (-not $shell.AppActivate($process.Id)) { throw 'Could not bring the window to the front' }
    Start-Sleep -Seconds 1
    Save-Screen '1-started'

    # Ctrl+O does nothing while the app is still starting, which takes longer on
    # some runs, so it is pressed until the dialog is in front.
    $main = $process.MainWindowHandle
    $opened = $false
    for ($try = 0; $try -lt 12 -and -not $opened; $try++) {
        # Takes the front back if something else has taken it.
        if (-not (Test-DialogInFront)) { [void]$shell.AppActivate($process.Id) }
        Start-Sleep -Seconds 1
        $shell.SendKeys('^o')
        Start-Sleep -Seconds 5
        $opened = Test-DialogInFront
    }
    if (-not $opened) { throw 'The folder dialog did not open' }
    "The dialog in front: $(Get-FrontTitle)"
    Save-Screen '2-folder-dialog'
    $shell.SendKeys($shoot)
    $shell.SendKeys('{ENTER}')
    Start-Sleep -Seconds 3
    # Enter on a typed path may only go into the folder; a second one chooses it.
    if (Test-DialogInFront) { $shell.SendKeys('{ENTER}') }
    Wait-Until 'the folder to be read' 60 { (Get-Log) -match 'Scanning directory.*cullsnap-smoke-shoot' }
    Start-Sleep -Seconds 10
    Save-Screen '3-folder'
    $shown = Measure-Colours '3-folder'
    "$shown of the $($colours.Count) photos' colours are on screen with the folder open"
    if ($shown -lt 3) { throw 'The photos of the folder are not on screen' }

    $shell.SendKeys('e')
    Start-Sleep -Seconds 3
    $shell.SendKeys('p')
    Start-Sleep -Seconds 3
    Save-Screen '4-photo-picked'
    if ((Measure-Colours '4-photo-picked') -lt 1) { throw 'No photo is on screen in the large view' }

    if (-not $process.CloseMainWindow()) { throw 'The window did not take the request to close' }
    if (-not $process.WaitForExit(30000)) { throw 'CullSnap did not end within 30 seconds of closing its window' }
}
catch {
    # Shown on the run's page, where the reason is found without the whole log.
    $last = (Get-Log) -split "`r?`n" | Select-Object -Last 12
    "::error::Windows start-up check: $($_.Exception.Message). In front: '$(Get-FrontTitle)'.%0A$($last -join '%0A')"
    Save-Screen 'failed'
    throw
}
finally {
    if (-not $process.HasExited) { Stop-Process -Id $process.Id -Force }
    Get-Log | Set-Content (Join-Path $Out 'cullsnap.log')
}

$log = Get-Log
if ($log -match '(?i)content security policy|panic') {
    throw 'The log has a panic or a refused resource, see cullsnap.log in the artifact'
}
'The app started, showed the photos of a folder and closed.'
