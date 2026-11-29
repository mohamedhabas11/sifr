param(
    [string]$ApiOrigin,
    [string]$CreateOnly,
    [string]$ReadLink
)

$ErrorActionPreference = 'Stop'
. "$PSScriptRoot/../src/lib/sifr.ps1"

if ($CreateOnly) { New-SifrLink -Secret $CreateOnly -HostUrl $ApiOrigin; return }
if ($ReadLink) { (Read-SifrLink $ReadLink).Text; return }

$failed = 0

function Test-Check([string]$Name, [scriptblock]$Body) {
    try {
        & $Body
        Write-Host "PASS $Name"
    } catch {
        $script:failed++
        Write-Host "FAIL $Name -- $($_.Exception.Message)"
    }
}

function Assert-Equal($Actual, $Expected) {
    if ($Actual -cne $Expected) { throw "expected '$Expected', got '$Actual'" }
}

function Assert-Throws([scriptblock]$Body, [string]$Pattern) {
    try { & $Body } catch {
        if ($_.Exception.Message -notmatch $Pattern) { throw "wrong error: $($_.Exception.Message)" }
        return
    }
    throw 'expected an error, none was thrown'
}

$key = 'K7bQ2mXp9vRt4nLw8zYc'
$goodFragment = "$key" + 'AbCdEfGhIjKlMnOpQrStUv'

Write-Host "PowerShell $($PSVersionTable.PSVersion) on .NET $([Environment]::Version)"

Test-Check 'V1 keys without passphrase' {
    $keys = Get-SifrKeys '' $key
    Assert-Equal $keys.ReadToken '5e6c13f429c1e6eb0c69bc2e67e98e7aa18db0a4bac73f943858694ac3fbe957'
    Assert-Equal $keys.ReadTokenHash '3bfecb0a1d1bc37a3e70eb843af6578ee1fa34c19fd059a89dfbdda4523bf396'
}

Test-Check 'V2 keys with passphrase' {
    $keys = Get-SifrKeys 'correct horse' $key
    Assert-Equal $keys.ReadToken '236c0385cdff9e6707c0ab1d20f936c0e6ab75dc5ce09170ca528cd39cc3a10f'
    Assert-Equal $keys.ReadTokenHash '323a850509f83d441ac10a8383cccbe356044213dd6439e9c7375eb788f35acc'
}

Test-Check 'V3 decrypts the published message' {
    $keys = Get-SifrKeys '' $key
    Assert-Equal (ConvertFrom-SifrCiphertext '9uCJlv0mLOve6cWh.-Z5xKVVauhg2NAM1n-AjlKZsT4m5sWjAYgKGql9AIl0' $keys.AesKey) 'hello from sifr'
}

Test-Check 'V5 link parsing' {
    $parts = ConvertFrom-SifrLink "https://sifr/v/#$goodFragment"
    Assert-Equal $parts.Origin 'https://sifr'
    Assert-Equal $parts.RandomKey $key
    Assert-Equal $parts.Id 'AbCdEfGhIjKlMnOpQrStUv'
}

Test-Check 'encrypt then decrypt, including non-ASCII' {
    $aesKey = (Get-SifrKeys 'pass' $key).AesKey
    foreach ($text in 'plain', "line1`nline2", 'Привет, мир 你好 🔐') {
        Assert-Equal (ConvertFrom-SifrCiphertext (ConvertTo-SifrCiphertext $text $aesKey) $aesKey) $text
    }
}

Test-Check 'two encryptions use different IVs' {
    $aesKey = (Get-SifrKeys '' $key).AesKey
    $first = (ConvertTo-SifrCiphertext 'same' $aesKey).Split('.')[0]
    $second = (ConvertTo-SifrCiphertext 'same' $aesKey).Split('.')[0]
    if ($first -ceq $second) { throw 'IV repeated' }
}

Test-Check 'random key is 20 alphabet characters' {
    $randomKey = New-SifrRandomKey
    if ($randomKey -cnotmatch '^[A-Za-z0-9_-]{20}\z') { throw 'bad key shape' }
}

Test-Check 'link: wrong length rejected' {
    Assert-Throws { ConvertFrom-SifrLink "https://sifr/v/#$($goodFragment.Substring(1))" } 'not a sifr'
}

Test-Check 'link: character outside the alphabet rejected' {
    Assert-Throws { ConvertFrom-SifrLink "https://sifr/v/#$($goodFragment.Substring(0, 41))!" } 'not a sifr'
}

Test-Check 'link: /f/ path rejected' {
    Assert-Throws { ConvertFrom-SifrLink "https://sifr/f/#$goodFragment" } 'not a sifr'
}

Test-Check 'link: uppercase /V/ path rejected' {
    Assert-Throws { ConvertFrom-SifrLink "https://sifr/V/#$goodFragment" } 'not a sifr'
}

Test-Check 'link: http on a non-loopback host rejected' {
    Assert-Throws { ConvertFrom-SifrLink "http://example.com/v/#$goodFragment" } 'loopback'
}

Test-Check 'link: http on loopback accepted' {
    Assert-Equal (ConvertFrom-SifrLink "http://127.0.0.1:8080/v/#$goodFragment").Origin 'http://127.0.0.1:8080'
}

Test-Check 'host: http on a non-loopback host rejected' {
    Assert-Throws { New-SifrLink -Secret 'x' -HostUrl 'http://example.com' } 'loopback'
}

if ($ApiOrigin) {
    Test-Check 'live: create then read, second read fails' {
        $text = 'secret ключ 🔐'
        $link = New-SifrLink -Secret $text -HostUrl $ApiOrigin
        Assert-Equal (Read-SifrLink $link).Text $text
        Assert-Throws { Read-SifrLink $link } 'no message'
    }

    Test-Check 'live: two views report one left' {
        $link = 'two views' | New-SifrLink -Views 2 -HostUrl $ApiOrigin
        Assert-Equal (Read-SifrLink $link).ViewsLeft 1
    }

    Test-Check 'live: wrong passphrase fails, correct one still works' {
        $link = New-SifrLink -Secret 'guarded' -Passphrase 'correct horse' -HostUrl $ApiOrigin
        Assert-Throws { Read-SifrLink $link } 'wrong key'
        Assert-Throws { Read-SifrLink $link -Passphrase 'nope' } 'wrong key'
        Assert-Equal (Read-SifrLink $link -Passphrase 'correct horse').Text 'guarded'
    }

    Test-Check 'live: invalid views rejected client-side' {
        Assert-Throws { New-SifrLink -Secret 'x' -Views 11 -HostUrl $ApiOrigin } 'Views'
    }

    Test-Check 'live: invalid expiry rejected client-side' {
        Assert-Throws { New-SifrLink -Secret 'x' -ExpiresInSeconds 0 -HostUrl $ApiOrigin } 'ExpiresInSeconds'
    }
}

if ($failed) { Write-Host "$failed check(s) failed"; exit 1 }
Write-Host 'All checks passed'
