# publish.ps1 — pushes this repository to GitHub.
#
# The repository has to be created under your own account, and the push has to
# be authenticated as you, so this script is the last step rather than something
# that could have run unattended. Nothing here reads, stores or prints a
# credential: Git Credential Manager handles sign-in in its own window.
#
#   .\publish.ps1 -User <your-github-username>
#
# If the repository does not exist yet, create an EMPTY one first (no README, no
# .gitignore, no licence) at https://github.com/new and name it "vela".

param(
    [Parameter(Mandatory = $true)][string]$User,
    [string]$Repo = "vela",
    [string]$Branch = "main"
)

$ErrorActionPreference = "Stop"
Set-Location $PSScriptRoot

$url = "https://github.com/$User/$Repo.git"

# Name the branch before the first push so the remote does not end up with
# whatever this clone happens to call it.
$current = (git rev-parse --abbrev-ref HEAD).Trim()
if ($current -ne $Branch) {
    Write-Host "renaming branch $current -> $Branch"
    git branch -M $Branch
}

$existing = git remote get-url origin 2>$null
if ($existing) {
    if ($existing.Trim() -ne $url) {
        Write-Host "origin currently points at $existing"
        Write-Host "repointing at $url"
        git remote set-url origin $url
    }
} else {
    git remote add origin $url
}

Write-Host ""
Write-Host "pushing $((git rev-list --count HEAD)) commits to $url"
Write-Host "a browser window may open so GitHub can confirm it is you."
Write-Host ""

git push -u origin $Branch
if ($LASTEXITCODE -ne 0) {
    Write-Host ""
    Write-Host "The push failed. The usual cause is that the repository does not"
    Write-Host "exist yet: create an empty one at https://github.com/new named"
    Write-Host "'$Repo', then run this again."
    exit 1
}

Write-Host ""
Write-Host "done: https://github.com/$User/$Repo"
Write-Host ""
Write-Host "To attach the built executable to a release, upload build\Vela.exe"
Write-Host "at https://github.com/$User/$Repo/releases/new"
