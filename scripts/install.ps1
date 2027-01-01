#requires -Version 5.1
# pegg installer for Windows - checks the system, downloads the latest GitHub
# release asset with a live progress bar, verifies it against checksums.txt,
# and installs pegg.exe (or pegg-offline.exe when PEGG_OFFLINE is set).
#
# Usage:
#   irm https://pegg.dev/install.ps1 | iex
#   $env:PEGG_OFFLINE='1'; irm https://pegg.dev/install.ps1 | iex
#   powershell -NoProfile -ExecutionPolicy Bypass -File .\install.ps1
#   $env:VERSION='v0.1.8'; .\install.ps1
#
# Env vars:
#   VERSION                  Release tag to install (default: latest)
#   PEGG_VERSION             Alias for VERSION
#   PEGG_OFFLINE             Set to 1/true to install pegg-offline instead of pegg
#   PREFIX                   Install directory (default: %LOCALAPPDATA%\Programs\pegg)
#   NO_COLOR                 Set to any value to disable colors
#   PEGG_NO_PATH             Set to any value to skip user PATH updates
#   PEGG_DOWNLOAD_BASE_URL   Override the release download base URL
#   PEGG_PLUGINS             Comma-separated official plugins to install without prompting (none = skip)
#   PEGG_NO_PLUGINS          Set to any value to skip the plugin picker
#   PEGG_PLUGINS_URL         Plugin catalog URL (default: https://cdn.pegg.dev/plugins.json)

& {
	$ErrorActionPreference = 'Stop'
	$ProgressPreference = 'SilentlyContinue'

	$Repo = 'peggco/pegg'
	$Offline = $false
	if ($env:PEGG_OFFLINE -and @('1', 'true', 'yes', 'offline') -contains $env:PEGG_OFFLINE.Trim().ToLowerInvariant()) {
		$Offline = $true
	}
	$Binary = if ($Offline) { 'pegg-offline' } else { 'pegg' }
	$State = @{
		StepLabel    = ''
		Interactive  = $true
		UseColor     = $true
		BarWidth     = 24
		FailureShown = $false
	}

	if ($env:NO_COLOR) { $State.UseColor = $false }
	try {
		if ([Console]::IsOutputRedirected) {
			$State.Interactive = $false
			$State.UseColor = $false
		}
	} catch {
		$State.Interactive = $false
		$State.UseColor = $false
	}

	function Fail {
		param([string]$Message)
		$State.FailureShown = $true
		Write-Host ''
		if ($State.UseColor) {
			Write-Host "   [x] $Message" -ForegroundColor Red
		} else {
			Write-Host "   [x] $Message"
		}
		throw $Message
	}

	function Get-HumanBytes {
		param([long]$Bytes)
		if ($Bytes -ge 1073741824) {
			$whole = [math]::Floor($Bytes / 1073741824)
			$frac = [math]::Floor((($Bytes % 1073741824) * 10) / 1073741824)
			return ("{0}.{1} GB" -f $whole, $frac)
		}
		if ($Bytes -ge 1048576) {
			$whole = [math]::Floor($Bytes / 1048576)
			$frac = [math]::Floor((($Bytes % 1048576) * 10) / 1048576)
			return ("{0}.{1} MB" -f $whole, $frac)
		}
		if ($Bytes -ge 1024) {
			return ("{0} KB" -f [math]::Floor($Bytes / 1024))
		}
		return "$Bytes B"
	}

	function Get-BytesOfFile {
		param([string]$Path)
		try {
			if (Test-Path -LiteralPath $Path -PathType Leaf) {
				return [long](Get-Item -LiteralPath $Path -ErrorAction Stop).Length
			}
		} catch { }
		return [long]0
	}

	function Begin-Step {
		param([string]$Label)
		$State.StepLabel = $Label
		if ($State.Interactive) {
			Write-Host ("`r   {0,-24}" -f $Label) -NoNewline
		}
	}

	function Write-ProgressLine {
		param([int]$Percent, [string]$Suffix)
		if (-not $State.Interactive) { return }
		if ($Percent -gt 100) { $Percent = 100 }
		if ($Percent -lt 0) { $Percent = 0 }
		$fill = [int](($Percent * $State.BarWidth) / 100)
		$empty = $State.BarWidth - $fill
		$bar = ('=' * $fill) + ('.' * $empty)
		$line = ("`r   {0,-24} [{1}] {2,3}%  {3}" -f $State.StepLabel, $bar, $Percent, $Suffix)
		$width = 100
		try {
			$consoleWidth = [Console]::WindowWidth
			if ($consoleWidth -gt 20) { $width = $consoleWidth - 1 }
		} catch { }
		if ($line.Length -lt $width) { $line = $line.PadRight($width) }
		Write-Host $line -NoNewline
	}

	function Complete-Step {
		param([string]$Text)
		if ($State.Interactive) {
			Write-Host ("`r   {0,-24} " -f $State.StepLabel) -NoNewline
			if ($State.UseColor) {
				Write-Host '[ok]' -ForegroundColor Green -NoNewline
			} else {
				Write-Host '[ok]' -NoNewline
			}
			Write-Host " $Text"
		} else {
			Write-Host ("   {0,-24} [ok] {1}" -f $State.StepLabel, $Text)
		}
	}

	function Save-Download {
		param(
			[string]$Url,
			[string]$Destination,
			[switch]$Quiet
		)
		$client = New-Object System.Net.WebClient
		$client.Headers.Add('User-Agent', 'pegg-installer')
		$client.Headers.Add('Accept', 'application/octet-stream,*/*')
		try {
			$task = $client.DownloadFileTaskAsync($Url, $Destination)
			if (-not $Quiet -and $State.Interactive) {
				$frames = 0
				$total = [long]0
				while (-not $task.IsCompleted) {
					$len = $null
					try { $len = $client.ResponseHeaders['Content-Length'] } catch { }
					if ($len) {
						try { $total = [long]$len } catch { $total = [long]0 }
					}
					$cur = Get-BytesOfFile $Destination
					if ($total -gt 0) {
						$pct = [int](($cur * 100) / $total)
						if ($pct -gt 99) { $pct = 99 }
						$suffix = "$(Get-HumanBytes $cur) / $(Get-HumanBytes $total)"
					} else {
						$pct = [int](($frames * 6) % 90 + 5)
						$suffix = Get-HumanBytes $cur
					}
					Write-ProgressLine $pct $suffix
					$frames = $frames + 1
					Start-Sleep -Milliseconds 100
				}
			}
			try {
				$task.GetAwaiter().GetResult()
			} catch {
				$ex = $_.Exception
				while ($ex.InnerException) { $ex = $ex.InnerException }
				throw $ex.Message
			}
		} finally {
			$client.Dispose()
		}
	}

	function Resolve-LatestTag {
		$client = New-Object System.Net.WebClient
		$client.Headers.Add('User-Agent', 'pegg-installer')
		$client.Headers.Add('Accept', 'application/vnd.github+json')
		try {
			$json = $client.DownloadString("https://api.github.com/repos/$Repo/releases/latest")
			$release = $json | ConvertFrom-Json
			if (-not $release.tag_name) {
				throw 'GitHub API response missing tag_name'
			}
			return [string]$release.tag_name
		} catch {
			$status = $null
			if ($_.Exception.Response) {
				try { $status = [int]$_.Exception.Response.StatusCode } catch { }
			}
			if ($status -eq 403 -or $status -eq 429) {
				throw 'GitHub API rate limited. Retry later or pin a version with $env:VERSION=''v0.1.8''.'
			}
			if ($status) {
				throw "GitHub API request failed (HTTP $status)."
			}
			throw "failed to fetch the latest release tag: $($_.Exception.Message)"
		} finally {
			$client.Dispose()
		}
	}

	function Get-PeggArch {
		$raw = $env:PROCESSOR_ARCHITECTURE
		if ($env:PROCESSOR_ARCHITEW6432) { $raw = $env:PROCESSOR_ARCHITEW6432 }
		if (-not $raw) {
			Fail 'could not detect the processor architecture; set PROCESSOR_ARCHITECTURE'
		}
		switch -Regex ([string]$raw) {
			'^(AMD64|X64)$' { return 'amd64' }
			'^(ARM64|Arm64)$' { return 'arm64' }
			default { Fail "unsupported architecture: $raw (supported: amd64, arm64)" }
		}
	}

	function Add-UserPath {
		param([string]$Directory)
		try {
			$current = [Environment]::GetEnvironmentVariable('Path', 'User')
			if ($null -eq $current) { $current = '' }
			$parts = @($current -split ';' | Where-Object { $_ -ne '' })
			foreach ($part in $parts) {
				if ($part.TrimEnd([char[]]'\') -ieq $Directory.TrimEnd([char[]]'\')) {
					return 'present'
				}
			}
			if ($current.Trim() -eq '') {
				$newPath = $Directory
			} else {
				$newPath = $current.TrimEnd(';') + ';' + $Directory
			}
			[Environment]::SetEnvironmentVariable('Path', $newPath, 'User')
			$after = [Environment]::GetEnvironmentVariable('Path', 'User')
			if ($after) {
				foreach ($part in ($after -split ';')) {
					if ($part.TrimEnd([char[]]'\') -ieq $Directory.TrimEnd([char[]]'\')) {
						return 'added'
					}
				}
			}
			return 'failed'
		} catch {
			return 'failed'
		}
	}

	function Show-Logo {
		$art = @'
   @@@@@@@@@@@@@       @@@@@@@@@       @@@@@@@@@      @@@@@@@@@@
   @@@@@@@@@@@@@@    @@@@@@@@@@@@    @@@@@@@@@@@@@  @@@@@@@@@@@@@@
   @@@@@      @@@@@ @@@@      @@@@  @@@@@     @@@@@@@@@@      @@@@@
   @@@@        @@@@@@@@@@@@@@@@@@@@@@@@         @@@@@@         @@@@
   @@@@        @@@@@@@@@@@@@@@@@@@@@@@@         @@@@@@         @@@@
   @@@@@      @@@@  @@@@@      @    @@@@@     @@@@@@@@@@      @@@@@
   @@@@@@@@@@@@@@    @@@@@@@@@@@@@   @@@@@@@@@@@@@@  @@@@@@@@@@@@@@
   @@@@ @@@@@@@        @@@@@@@@@       @@@@@@@@@@@@    @@@@@@@@@@@@
   @@@@                                        @@@@            @@@@
   @@@@                              @@@@    @@@@@@  @@@@    @@@@@
   @@@@                              @@@@@@@@@@@@@  @@@@@@@@@@@@@
                                     @@@@@@@        @@@@@@@@
'@
		$subtitle = if ($Offline) {
			'hands-free AI coding agent  -  offline mode  -  https://pegg.dev'
		} else {
			'hands-free AI coding agent  -  https://pegg.dev'
		}
		Write-Host ''
		if ($State.UseColor) {
			Write-Host $art -ForegroundColor Cyan
			Write-Host "   $subtitle" -ForegroundColor DarkGray
		} else {
			Write-Host $art
			Write-Host "   $subtitle"
		}
		Write-Host ''
	}

	function Get-PluginCatalog {
		param([string]$Arch)
		$headers = @{ 'User-Agent' = 'pegg-installer' }
		try {
			$entries = Invoke-RestMethod -Uri $PluginsUrl -UseBasicParsing -Headers $headers -TimeoutSec 20 -ErrorAction Stop
		} catch {
			return [pscustomobject]@{ Ok = $false; Items = @() }
		}
		$list = @()
		$fallback = @()
		foreach ($entry in @($entries)) {
			if (-not $entry.isOfficial) { continue }
			$tags = ''
			if ($entry.tags) { $tags = (@($entry.tags) -join ' ') }
			$item = [pscustomobject]@{
				Id          = [string]$entry.id
				Name        = [string]$entry.name
				Description = [string]$entry.description
				Tags        = $tags
			}
			$fallback += $item
			$platforms = @()
			if ($entry.platforms) { $platforms = @($entry.platforms) }
			if ($platforms.Count -gt 0 -and ($platforms -notcontains 'windows')) { continue }
			$arches = @()
			if ($entry.arch) { $arches = @($entry.arch) }
			if ($arches.Count -gt 0 -and ($arches -notcontains $Arch)) { continue }
			$list += $item
		}
		return [pscustomobject]@{ Ok = $true; Items = @($list); Fallback = @($fallback) }
	}

	function Sort-PluginDefaults {
		param([object[]]$Catalog)
		$out = @()
		foreach ($key in $DefaultPluginKeys) {
			foreach ($item in $Catalog) {
				if ($item.Id.EndsWith('/pegg-' + $key) -or $item.Id.EndsWith('/' + $key)) {
					$out += $item
					break
				}
			}
		}
		foreach ($item in $Catalog) {
			$isDefault = $false
			foreach ($key in $DefaultPluginKeys) {
				if ($item.Id.EndsWith('/pegg-' + $key) -or $item.Id.EndsWith('/' + $key)) {
					$isDefault = $true
					break
				}
			}
			if (-not $isDefault) { $out += $item }
		}
		return @($out)
	}

	function Resolve-PluginKey {
		param([object[]]$Catalog, [string]$Key)
		if (-not $Key) { return '' }
		foreach ($item in $Catalog) {
			if ($item.Id -eq $Key) { return $item.Id }
		}
		$suffix = 'pegg-' + $Key
		foreach ($item in $Catalog) {
			if ($item.Id.EndsWith('/' + $suffix) -or $item.Id.EndsWith('/' + $Key)) { return $item.Id }
		}
		return ''
	}

	function Get-PluginVisible {
		param([object[]]$Catalog, [string]$Query)
		$q = $Query.ToLowerInvariant()
		if (-not $q) { return @($Catalog) }
		$out = @()
		foreach ($item in $Catalog) {
			$hay = ($item.Id + ' ' + $item.Name + ' ' + $item.Description + ' ' + $item.Tags).ToLowerInvariant()
			if ($hay.Contains($q)) { $out += $item }
		}
		return @($out)
	}

	function Write-PluginScreen {
		param($State, [object[]]$Lines, [int]$Height)
		$width = 100
		try {
			$consoleWidth = [Console]::WindowWidth
			if ($consoleWidth -gt 20) { $width = $consoleWidth - 1 }
		} catch { }
		$padded = New-Object System.Collections.Generic.List[string]
		foreach ($line in $Lines) {
			$text = [string]$line
			if ($text.Length -gt $width) { $text = $text.Substring(0, $width) }
			$padded.Add($text.PadRight($width))
		}
		while ($padded.Count -lt $Height) { $padded.Add((' ' * $width)) }
		$block = ($padded -join "`n")
		try { [Console]::SetCursorPosition(0, [int]$State.Top) } catch { }
		try {
			[Console]::Write($block)
		} catch {
			Write-Host $block -NoNewline
		}
	}

	function Show-PluginPicker {
		param([object[]]$Catalog)
		$picker = @{
			Query    = ''
			Cursor   = 0
			Scroll   = 0
			Selected = @{}
			Visible  = @($Catalog)
			Top      = 0
		}
		foreach ($item in $Catalog) {
			foreach ($key in $DefaultPluginKeys) {
				if ($item.Id.EndsWith('/pegg-' + $key) -or $item.Id.EndsWith('/' + $key)) {
					$picker.Selected[$item.Id] = $true
				}
			}
		}

		$height = $PluginRows + 6
		for ($i = 0; $i -lt $height; $i++) { Write-Host '' }
		try { $picker.Top = [Math]::Max(0, [Console]::CursorTop - $height) } catch { $picker.Top = 0 }

		$cancel = $false
		$done = $false
		try { [Console]::CursorVisible = $false } catch { }
		try { [Console]::TreatControlCAsInput = $true } catch { }
		try {
			while (-not $done) {
				$lines = New-Object System.Collections.Generic.List[string]
				$lines.Add('   Plugins')
				$lines.Add("   official only - $PluginsUrl")
				$lines.Add('')
				$lines.Add("   Search: $($picker.Query)_")
				$lines.Add('')
				if ($picker.Visible.Count -eq 0) {
					$lines.Add('   no official plugins match the search')
				} else {
					$end = [Math]::Min($picker.Scroll + $PluginRows, $picker.Visible.Count)
					for ($i = $picker.Scroll; $i -lt $end; $i++) {
						$item = $picker.Visible[$i]
						$mark = '[ ]'
						if ($picker.Selected.ContainsKey($item.Id)) { $mark = '[x]' }
						$arrow = ' '
						if ($i -eq $picker.Cursor) { $arrow = '>' }
						$name = $item.Name
						if ($name.Length -gt 20) { $name = $name.Substring(0, 17) + '...' }
						$desc = $item.Description
						if ($desc.Length -gt 42) { $desc = $desc.Substring(0, 39) + '...' }
						$lines.Add(("   {0} {1} {2,-20} {3}" -f $arrow, $mark, $name, $desc))
					}
				}
				$lines.Add('')
				$lines.Add(("   {0} selected" -f $picker.Selected.Count))
				$lines.Add('   up/down move - space toggle - enter install - type to search - esc skip')
				Write-PluginScreen -State $picker -Lines @($lines) -Height $height

				$key = [Console]::ReadKey($true)
				if ($key.Key -eq [ConsoleKey]::C -and (($key.Modifiers -band [ConsoleModifiers]::Control) -ne 0)) {
					$cancel = $true
					$done = $true
					continue
				}
				switch ($key.Key) {
					'UpArrow' {
						if ($picker.Visible.Count -gt 0) {
							$picker.Cursor--
							if ($picker.Cursor -lt 0) { $picker.Cursor = $picker.Visible.Count - 1 }
						}
					}
					'DownArrow' {
						if ($picker.Visible.Count -gt 0) {
							$picker.Cursor++
							if ($picker.Cursor -ge $picker.Visible.Count) { $picker.Cursor = 0 }
						}
					}
					'Spacebar' {
						if ($picker.Visible.Count -gt 0) {
							$id = $picker.Visible[$picker.Cursor].Id
							if ($picker.Selected.ContainsKey($id)) { $picker.Selected.Remove($id) } else { $picker.Selected[$id] = $true }
						}
					}
					'Enter' {
						$done = $true
					}
					'Escape' {
						$cancel = $true
						$done = $true
					}
					'Backspace' {
						if ($picker.Query.Length -gt 0) {
							$picker.Query = $picker.Query.Substring(0, $picker.Query.Length - 1)
							$picker.Cursor = 0
							$picker.Scroll = 0
							$picker.Visible = @(Get-PluginVisible -Catalog $Catalog -Query $picker.Query)
						}
					}
					default {
						$ch = [string]$key.KeyChar
						if ($ch.Length -gt 0 -and $ch -match '^[A-Za-z0-9._/-]$') {
							$picker.Query += $ch
							$picker.Cursor = 0
							$picker.Scroll = 0
							$picker.Visible = @(Get-PluginVisible -Catalog $Catalog -Query $picker.Query)
						}
					}
				}
				if ($picker.Visible.Count -gt 0) {
					if ($picker.Cursor -lt $picker.Scroll) { $picker.Scroll = $picker.Cursor }
					if ($picker.Cursor -ge $picker.Scroll + $PluginRows) { $picker.Scroll = $picker.Cursor - $PluginRows + 1 }
				} else {
					$picker.Cursor = 0
					$picker.Scroll = 0
				}
			}
		} finally {
			try { [Console]::CursorVisible = $true } catch { }
			try { [Console]::TreatControlCAsInput = $false } catch { }
		}
		Write-Host ''
		$selectedIds = @()
		foreach ($item in $Catalog) {
			if ($picker.Selected.ContainsKey($item.Id)) { $selectedIds += $item.Id }
		}
		return [pscustomobject]@{ Cancelled = $cancel; Ids = @($selectedIds) }
	}

	function Install-SelectedPlugins {
		param([string]$Dest, [string[]]$Ids)
		$ok = 0
		$failed = 0
		foreach ($id in @($Ids)) {
			Begin-Step 'Plugin'
			$LASTEXITCODE = 0
			$output = @(& $Dest plugins install $id 2>&1)
			if ($LASTEXITCODE -eq 0) {
				Complete-Step $id
				$ok++
			} else {
				$failed++
				if ($State.Interactive) { Write-Host ("`r   {0,-24} " -f 'Plugin') -NoNewline }
				if ($State.UseColor) {
					Write-Host '[x]' -ForegroundColor Red -NoNewline
				} else {
					Write-Host '[x]' -NoNewline
				}
				Write-Host " $id"
				$last = @($output | Where-Object { ("$_".Trim()) -ne '' } | Select-Object -Last 1)
				if ($last.Count -gt 0) {
					if ($State.UseColor) {
						Write-Host "     $($last[0])" -ForegroundColor DarkGray
					} else {
						Write-Host "     $($last[0])"
					}
				}
			}
		}
		if ($ok -gt 0) {
			if ($State.UseColor) {
				Write-Host "   $ok plugin(s) installed" -ForegroundColor DarkGray
			} else {
				Write-Host "   $ok plugin(s) installed"
			}
		} elseif ($failed -eq 0) {
			if ($State.UseColor) {
				Write-Host '   no plugins selected' -ForegroundColor DarkGray
			} else {
				Write-Host '   no plugins selected'
			}
		}
	}

	function Install-PeggPlugins {
		param([string]$Dest, [string]$Arch)
		if ($env:PEGG_NO_PLUGINS) { return }

		$result = Get-PluginCatalog -Arch $Arch
		if (-not $result.Ok) {
			if ($State.UseColor) {
				Write-Host '   [!] could not load the plugin catalog; skipping plugins' -ForegroundColor Yellow
			} else {
				Write-Host '   [!] could not load the plugin catalog; skipping plugins'
			}
			return
		}
		$catalog = @($result.Items)
		if ($catalog.Count -eq 0) {
			$catalog = @($result.Fallback)
			if ($catalog.Count -gt 0) {
				if ($State.UseColor) {
					Write-Host '   platform metadata incomplete; showing all official plugins' -ForegroundColor DarkGray
				} else {
					Write-Host '   platform metadata incomplete; showing all official plugins'
				}
			}
		}
		if ($catalog.Count -eq 0) {
			$message = "   no official plugins available for windows/$Arch"
			if ($State.UseColor) {
				Write-Host $message -ForegroundColor DarkGray
			} else {
				Write-Host $message
			}
			return
		}

		$ids = @()
		if ($env:PEGG_PLUGINS) {
			foreach ($token in ($env:PEGG_PLUGINS -split ',')) {
				$entry = $token.Trim()
				if (-not $entry -or $entry -eq 'none') { continue }
				$id = Resolve-PluginKey -Catalog $catalog -Key $entry
				if ($id) {
					$ids += $id
				} else {
					if ($State.UseColor) {
						Write-Host "   [!] unknown plugin: $entry" -ForegroundColor Yellow
					} else {
						Write-Host "   [!] unknown plugin: $entry"
					}
				}
			}
		} else {
			$interactive = $State.Interactive
			try { if ([Console]::IsInputRedirected) { $interactive = $false } } catch { $interactive = $false }
			if (-not $interactive) {
				if ($State.UseColor) {
					Write-Host '   plugins skipped (non-interactive)' -ForegroundColor DarkGray
				} else {
					Write-Host '   plugins skipped (non-interactive)'
				}
				return
			}
			$selection = Show-PluginPicker -Catalog $catalog
			if ($selection.Cancelled) {
				if ($State.UseColor) {
					Write-Host '   plugin selection skipped' -ForegroundColor DarkGray
				} else {
					Write-Host '   plugin selection skipped'
				}
				return
			}
			$ids = @($selection.Ids)
		}

		Install-SelectedPlugins -Dest $Dest -Ids $ids
	}

	function Invoke-PeggInstall {
		$ErrorActionPreference = 'Stop'

		if ($PSVersionTable.PSVersion -lt [version]'5.1') {
			Fail 'PowerShell 5.1 or newer is required.'
		}
		if ($env:OS -ne 'Windows_NT') {
			$unixInstall = if ($Offline) {
				'curl -fsSL https://pegg.dev/install | bash -s -- --offline'
			} else {
				'curl -fsSL https://pegg.dev/install | bash'
			}
			Fail "install.ps1 is for Windows. On macOS or Linux use: $unixInstall"
		}

		try {
			[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
		} catch { }

		Show-Logo

		Begin-Step 'System'
		$os = 'windows'
		$arch = Get-PeggArch
		$asset = "${Binary}_${os}_${arch}"
		$assetFile = "$asset.zip"
		Complete-Step "$os/$arch - $assetFile"

		Begin-Step 'Release'
		$tag = $null
		if ($env:VERSION) {
			$tag = $env:VERSION.Trim()
		} elseif ($env:PEGG_VERSION) {
			$tag = $env:PEGG_VERSION.Trim()
		} else {
			$tag = Resolve-LatestTag
		}
		if (-not $tag) { Fail 'failed to fetch the latest release tag' }
		if ($tag -ieq 'latest') { $tag = Resolve-LatestTag }
		if ($tag -notmatch '^v') { $tag = "v$tag" }
		Complete-Step $tag

		$repoBase = "https://github.com/$Repo/releases"
		if ($env:PEGG_DOWNLOAD_BASE_URL) {
			$downloadBase = $env:PEGG_DOWNLOAD_BASE_URL.TrimEnd('/')
		} else {
			$downloadBase = "$repoBase/download"
		}

		$tmpDir = Join-Path ([IO.Path]::GetTempPath()) ("pegg-" + [Guid]::NewGuid().ToString('N'))
		New-Item -ItemType Directory -Path $tmpDir -Force | Out-Null

		try {
			Begin-Step 'Download'
			$archivePath = Join-Path $tmpDir $assetFile
			$assetUrl = "$downloadBase/$tag/$assetFile"
			try {
				Save-Download -Url $assetUrl -Destination $archivePath
			} catch {
				Fail "failed to download $assetFile (release $tag may not exist): $($_.Exception.Message)"
			}
			$size = Get-HumanBytes (Get-BytesOfFile $archivePath)
			Complete-Step $size

			Begin-Step 'Verify'
			$checksumsPath = Join-Path $tmpDir 'checksums.txt'
			try {
				Save-Download -Url "$downloadBase/$tag/checksums.txt" -Destination $checksumsPath -Quiet
			} catch {
				if ($env:PEGG_DOWNLOAD_BASE_URL) {
					Fail "failed to download checksums.txt for $tag"
				}
				try {
					Save-Download -Url "$repoBase/latest/download/checksums.txt" -Destination $checksumsPath -Quiet
				} catch {
					Fail 'failed to download checksums.txt'
				}
			}

			$expected = $null
			foreach ($line in [IO.File]::ReadAllLines($checksumsPath)) {
				$match = [regex]::Match($line.Trim(), '^([0-9a-fA-F]{64})\s+\*?(.+)$')
				if (-not $match.Success) { continue }
				$name = [IO.Path]::GetFileName($match.Groups[2].Value.Trim())
				if ($name -eq $assetFile) {
					$expected = $match.Groups[1].Value.ToLowerInvariant()
					break
				}
			}
			if (-not $expected) { Fail "no checksum entry found for $assetFile" }

			$actual = (Get-FileHash -LiteralPath $archivePath -Algorithm SHA256).Hash.ToLowerInvariant()
			if ($actual -ne $expected) {
				Fail "checksum mismatch for $assetFile`n  expected $expected`n  actual   $actual`n  refusing to install"
			}
			Complete-Step 'sha256 matched'

			Begin-Step 'Extract'
			Add-Type -AssemblyName System.IO.Compression.FileSystem -ErrorAction SilentlyContinue
			$extractDir = Join-Path $tmpDir 'extract'
			New-Item -ItemType Directory -Path $extractDir -Force | Out-Null
			try {
				[System.IO.Compression.ZipFile]::ExtractToDirectory($archivePath, $extractDir)
			} catch {
				Fail "failed to extract $($assetFile): $($_.Exception.Message)"
			}
			$binary = Get-ChildItem -LiteralPath $extractDir -Recurse -File -Filter "${Binary}.exe" | Select-Object -First 1
			if (-not $binary) { Fail "${Binary}.exe not found inside $assetFile" }
			Complete-Step "${Binary}.exe unpacked"

			Begin-Step 'Install'
			$prefix = $null
			if ($env:PREFIX) {
				$prefix = $env:PREFIX.Trim()
			} elseif ($env:LOCALAPPDATA) {
				$programsDir = if ($Offline) { 'Programs\pegg-offline' } else { 'Programs\pegg' }
				$prefix = Join-Path $env:LOCALAPPDATA $programsDir
			}
			if (-not $prefix) {
				Fail 'could not determine the install directory; set PREFIX'
			}

			try {
				New-Item -ItemType Directory -Path $prefix -Force | Out-Null
			} catch {
				Fail "failed to create $prefix (try a user-writable PREFIX): $($_.Exception.Message)"
			}

			$dest = Join-Path $prefix "${Binary}.exe"
			try {
				Copy-Item -LiteralPath $binary.FullName -Destination $dest -Force
			} catch {
				Fail "failed to install to $dest - close any running $Binary process and retry ($($_.Exception.Message))"
			}
			try { Unblock-File -LiteralPath $dest -ErrorAction Stop } catch { }
			Complete-Step $dest

			$pathStatus = 'skipped'
			if (-not $env:PEGG_NO_PATH) {
				$pathStatus = Add-UserPath -Directory $prefix
				$inProcess = $false
				foreach ($part in ($env:Path -split ';')) {
					if ($part.TrimEnd([char[]]'\') -ieq $prefix.TrimEnd([char[]]'\')) {
						$inProcess = $true
						break
					}
				}
				if (-not $inProcess) {
					if ([string]$env:Path -eq '') {
						$env:Path = $prefix
					} else {
						$env:Path = $env:Path.TrimEnd(';') + ';' + $prefix
					}
				}
			}

			Install-PeggPlugins -Dest $dest -Arch $arch

			Write-Host ''
			if ($State.UseColor) {
				Write-Host "   [ok] $Binary $tag installed successfully" -ForegroundColor Green
			} else {
				Write-Host "   [ok] $Binary $tag installed successfully"
			}
			Write-Host "   $dest"

			$version = $null
			try { $version = (& $dest version 2>$null | Out-String).Trim() } catch { }
			if ($version) { Write-Host "   $version" }

			if ($env:PEGG_NO_PATH) {
				if ($State.UseColor) {
					Write-Host "   -> add $prefix to your PATH to run '$Binary' from any directory" -ForegroundColor Yellow
				} else {
					Write-Host "   -> add $prefix to your PATH to run '$Binary' from any directory"
				}
			} elseif ($pathStatus -eq 'added') {
				if ($State.UseColor) {
					Write-Host "   -> PATH updated; restart your terminal to use '$Binary' everywhere" -ForegroundColor Yellow
				} else {
					Write-Host "   -> PATH updated; restart your terminal to use '$Binary' everywhere"
				}
			} elseif ($pathStatus -eq 'failed') {
				if ($State.UseColor) {
					Write-Host "   -> could not update PATH automatically; add $prefix manually" -ForegroundColor Yellow
				} else {
					Write-Host "   -> could not update PATH automatically; add $prefix manually"
				}
			}

			Write-Host ''
			if ($Offline) {
				Write-Host '   next: pegg-offline    -    https://docs.pegg.dev/pegg/offline/'
			} else {
				Write-Host '   next: pegg login    -    pegg'
			}
			Write-Host ''
		} finally {
			if ($tmpDir -and (Test-Path -LiteralPath $tmpDir)) {
				Remove-Item -LiteralPath $tmpDir -Recurse -Force -ErrorAction SilentlyContinue
			}
		}
	}

	try {
		Invoke-PeggInstall
	} catch {
		if (-not $State.FailureShown) {
			Write-Host ''
			if ($State.UseColor) {
				Write-Host "   [x] $($_.Exception.Message)" -ForegroundColor Red
			} else {
				Write-Host "   [x] $($_.Exception.Message)"
			}
		}
		if ($PSCommandPath) { exit 1 }
	}
}
