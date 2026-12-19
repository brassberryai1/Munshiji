Munimji phone - GitHub Pages copy (v1.180)

Put every file in this folder at the ROOT of the repository, unchanged.
Settings -> Pages -> Source: Deploy from a branch, branch main, folder / (root).
The page then lives at https://<github-user>.github.io/<repo>/

Files: index.html, data.js, drive.js, sw.js, manifest.webmanifest,
icon-192.png, icon-512.png, cover.jpg, .nojekyll

One-time Firebase setting: add <github-user>.github.io to
Authentication -> Settings -> Authorized domains. Without that, Google refuses
the sign-in from this address (auth/unauthorized-domain).

To ship a new version: replace index.html, replace data.js/drive.js if they
changed, bump ?v= in the script tags and CACHE in sw.js, commit. Opening the
page again picks it up; no cache clearing, no reinstall.
