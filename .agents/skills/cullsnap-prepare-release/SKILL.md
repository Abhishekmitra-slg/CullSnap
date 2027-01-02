---
name: cullsnap-prepare-release
description: Prepare and rehearse a release of CullSnap without publishing it. Use when asked about releasing, versions, the changelog or signing. Publishing always needs the maintainer's explicit yes.
---
# Prepare a release

Pushing a version tag publishes to everyone at once: the release on GitHub, the update inside the app and the Homebrew cask. It can't be taken back. Do everything up to that point, then ask the maintainer.

1. All checks on `main` have passed, and no open pull request has to go out with this release.
2. Read the pages in `frontend/src/guide/pages` once against the built app.
3. Look for parts that wait for a release: `exclude` in `docs/_config.yml`, and open pull requests that say so.
4. Choose the version. New features raise the middle number, fixes the last one.
5. Rehearse: start the workflow "Wails Build" by hand in the Actions tab, with a made-up version. It builds and signs the same files and publishes nothing.
6. Try the files of the rehearsal on each system you can. Say which ones nobody tried.
7. Show the maintainer the version, the changes, what is untested, and the rehearsal. Wait for a clear yes.
8. Only then push the tag, and watch `release.yml` to its end.

A release that went wrong is followed by a new version, never by a moved tag.
