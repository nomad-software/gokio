# CLAUDE.md

`gokio`: KDE Frameworks 6 KIO bindings for Go, module `github.com/nomad-software/gokio`.

## Design

- **Zero dependency on Qute and zero Qt class bindings.** Qt bindings (and `QApplication` lifecycle) are owned by the host application (e.g., Qute). `gokio` binds only KDE KIO (`KIOCore`, `KIOGui`, `KIOWidgets`, `KIOFileWidgets`) plus the 4 `KF6CoreAddons` job base classes (`KJob`, `KCompositeJob`, `KJobUiDelegate`, `KJobTrackerInterface`).
- **Zero Python in the repository.** The IR extractor (`cmd/irgen`, behind `-tags irgen`) and binding generator (`cmd/kiogen`) are 100% Go.
- **No double free or dangling pointer reachable from ordinary Go code.** Ownership rules live declaratively in `spec/classes/*.yaml` and `spec/overlays/*.yaml`.

## Architecture

```
KF6 headers --libclang (cmd/irgen -tags irgen)--> spec/ir/*.json --+
                                                  spec/classes/    +--> cmd/kiogen --> kcoreaddons/ kiocore/ kiogui/ kiowidgets/ kiofilewidgets/
                                                  spec/overlays/ --+                   COVERAGE.md, ownership_gen_test.go
                                                                                       -c-out <dir> (standalone C11/C++17 libkioc)
                                                                                       -lumen-out <dir> (standalone Lumen kio library)

run time: app (with Qute/Qt host) -> gokio.Attach() -> kiocore/kiogui/kiowidgets/kiofilewidgets (generated Go + C++ shim) -> KF6 KIO
                                                    \-> internal/rt (handles, registry, pins, anchoring, keeps, cleanup queue)
```

## Type Mapping (Zero Qt Bindings)

- `QString`, `QStringView`, `QAnyStringView`, `QUrl` → `string` (`gokio_str` / `kioc_str`)
- `QByteArray`, `QByteArrayView` → `[]byte` (`gokio_str` / `kioc_str`)
- `QStringList`, `QList<QUrl>` → `[]string` (`gokio_list` / `kioc_list`)
- `QDateTime` → `time.Time` (UTC ms, `INT64_MIN` for invalid/zero)
- `KIO::MetaData` → `map[string]string`
- `KFileItemList` → `[]*KFileItem`
- `KIO::UDSEntryList` → `[]*UDSEntry`
- External Qt/KF6 object & widget pointers (`QObject*`, `QWidget*`, `QAction*`, `QMenu*`, `QMimeData*`, `QIODevice*`, `QEvent*`, etc.) → `unsafe.Pointer` (Go) / `void *` (C) / `*inout void` (Lumen). Constructor `parent` arguments of type `QObject*`/`QWidget*` automatically apply `transfer-this` (`Parented` when non-nil, `Owned` when nil).
- External Qt/KF6 enums & `QFlags` (`QFile::Permissions`, `QIODevice::OpenMode`, `Qt::DropActions`, `QDir::SortFlags`, etc.) → `int64`.
- Qt value/geometry/model types (`QPoint`, `QSize`, `QRect`, `QMargins`, `QColor`, `QModelIndex`, `QVariant`, `QIcon`, `QPixmap`, `QImage`, `QMimeType`, etc.) are deliberately not bound in `gokio`.

## Working in the Repo

```sh
go test ./...                           # all tests (headless offscreen QApplication in gokiotest)
go test -tags gokio_debug ./...         # debug thread and call-site checks
go generate ./kcoreaddons               # = go run ./cmd/kiogen -root .
go vet ./... && gofmt -l .
go run -tags irgen ./cmd/irgen          # regenerate spec/ir/*.json for a new KF6 version (needs libclang)
```

- Never edit `*_gen.*`, `gokio_common.h`, `ownership_gen_test.go`, `export_gen_test.go`, or `COVERAGE.md` directly; edit `spec/` or `cmd/kiogen/` and regenerate.
- Generation must be idempotent, warning-free, and leave `Nothing is open.` in `COVERAGE.md`.
