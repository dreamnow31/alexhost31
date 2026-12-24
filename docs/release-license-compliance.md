# Release source and license notices

The imported WDTT-Plus source is licensed under GPL-3.0. Any distributed server bundle must carry the repository's exact `LICENSE` file and a `SOURCE-CODE.txt` notice that identifies the exact AlexHost31 source commit.

The release bundle preparation script now:
- copies `LICENSE` into the release-ready directory and server archive;
- writes the exact Git commit and source-tree URL into `SOURCE-CODE.txt`;
- verifies both files and their permissions before accepting a release-ready directory;
- verifies the archive contains the same license and source notice.

The Android APKs remain separate release assets. The release page must link to the same source commit; do not publish a release built from an untagged or dirty source tree. This is a technical compliance safeguard, not legal advice.