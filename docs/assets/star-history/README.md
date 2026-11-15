# Star History Charts

Static SVG charts committed to the repo so README embeds keep working without
depending on `api.star-history.com` (which broke after GitHub restricted the
public stargazers API in 2026).

- `star-history-light.svg` — light theme
- `star-history-dark.svg` — dark theme

## Regenerate locally

Requires Python 3.6+, [gh CLI](https://cli.github.com/) authenticated as a
repo admin/collaborator (stargazers list is no longer public).

```bash
# From repo root
tmpdir=$(mktemp -d)
git clone --depth 1 https://github.com/carsteneu/mystarhistory.git "$tmpdir/mystarhistory"
python3 "$tmpdir/mystarhistory/mystarhistory.py" \
  --repo binaricat/Netcatty \
  --output docs/assets/star-history/star-history-light.svg
python3 "$tmpdir/mystarhistory/mystarhistory.py" \
  --repo binaricat/Netcatty \
  --dark \
  --output docs/assets/star-history/star-history-dark.svg
```

The automated Star History workflow has been removed. Regenerate the charts
locally with the commands above and commit the updated SVG files.
