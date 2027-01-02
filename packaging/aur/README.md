# AUR packages

- rimokon builds the latest release from source.
- rimokon-bin installs the same release's prebuilt rimokon-linux-* executable with its support files.

They conflict with each other, and with beam-tv, beam-tv-bin and beam-tv-git, the packages from
before the new name. Those get no more releases. `yay -S rimokon-bin` takes the old package's
place after one yes. An update that asks nothing (yay --noconfirm, as Omarchy's update runs it)
never makes that move: it leaves the old package at the version it has.

Both share rimokon.install and install-files.sh, which takes the files that Nix has too from
../shared-files. The release workflow fills the version and checksums from the CI-approved tag
before building. A local source build runs a short version and native unit check.

The AUR workflow builds both and runs the test packages that use Arch's own tools; the rest of
the suite runs in ci.yml. In a disposable Arch container, check-upgrade.sh takes beam-tv-bin
0.10.1, 0.12.0 and 0.13.0, and rimokon-bin 0.13.0, to the new package. The finished prebuilt
package must contain the exact release executable on both architectures. The arm64 comparison
packages the original arm64 asset without running it on x86_64; the native release job tests
that binary.

The release workflow publishes both with the deployment key. It stops before the first if the
AUR won't let it push one of them. Without the deployment key it builds and verifies but does
not publish.
