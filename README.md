# darkroom

A command-line tool for organising photos and videos. It opens each event in Preview, lets you describe and tag it, and files everything under names that hold those details:

    2025-12-12_143205 pompeii graffiti -- historical italy @june.heic

The filenames are the permanent record, so there is no lock-in. The search index can be rebuilt from them at any time.

**[Read the manual](MANUAL.md)** for setup and everyday use.

## Build

    brew install go exiftool
    go build -o darkroom .
    ./darkroom help

It runs on macOS and Linux.

## Tests

    go test ./...

On a Mac, these also drive the real apps:

    PHOTO_PREVIEW_TEST=1 go test ./internal/viewer
    PHOTO_VIDEO_TEST=/path/to/video.mov go test ./internal/viewer

## Code

| Folder | Purpose |
|---|---|
| `main.go`, `importing.go`, `organising.go`, `searching.go`, `unknown.go` | Commands |
| `internal/config` | Settings from environment variables |
| `internal/filename` | The filename format |
| `internal/media` | Finds files; reads dates and locations with ExifTool |
| `internal/inbox` | Duplicates, pairs and events |
| `internal/library` | Checked copying, undo, renaming, tags and people |
| `internal/review` | The review screen |
| `internal/index` | Search |
| `internal/cli` | Commands and their options |
| `internal/place` | Offline place names |
| `internal/viewer` | Opens and closes photos and videos |

## Licence

The code is under the [MIT licence](LICENSE). The place names in `internal/place/places.tsv.gz` are not: they are a trimmed copy of `cities1000` from [GeoNames](https://www.geonames.org/), licensed under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/).
