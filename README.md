# gokio

KDE Frameworks 6 **KIO** bindings for Go, built with the same architecture as [qute](https://github.com/nomad-software/qute): declarative YAML ownership specs, checked-in JSON IR, automatic GC cleanup on the Qt GUI thread, and standalone **C11/C++17** (`-c-out`) and **Lumen** (`-lumen-out`) binding emitters.

`gokio` has **zero dependency on Qute** and binds **no Qt types**. Your application (for example, using Qute for Qt 6) owns `QApplication` and the Qt event loop; Qt object pointers (`QObject*`, `QWidget*`, `QAction*`, `QMenu*`, etc.) cross the `gokio` boundary as `unsafe.Pointer` (Go), `void *` (C), or `*inout void` (Lumen).

## Modules

| Package | KDE Framework library | Highlights |
| --- | --- | --- |
| `kcoreaddons` | `KF6CoreAddons` | `KJob`, `KCompositeJob`, `KJobUiDelegate`, `KJobTrackerInterface`, `Ownership`, `Connection` |
| `kiocore` | `KF6KIOCore` | `Stat`, `ListDir`, `StoredGet`, `StoredPut`, `Copy`, `Move`, `Del`, `Trash`, `Mkdir`, `Mkpath`, `FileCopy`, `DirectorySize`, `FileSystemFreeSpace`, `KFileItem`, `UDSEntry`, `KCoreDirLister`, `KProtocolInfo`, `KProtocolManager`, `KACL`, `KFileFilter`, `KSambaShare` |
| `kiogui` | `KF6KIOGui` | `OpenUrlJob`, `ApplicationLauncherJob`, `CommandLauncherJob`, `OpenFileManagerWindowJob`, `FavIconRequestJob`, `PreviewJob`, `KCoreUrlNavigator`, `KUriFilter` |
| `kiowidgets` | `KF6KIOWidgets` | `KDirLister`, `KDirModel`, `KFileItemActions`, `KFileItemDelegate`, `KUrlRequester`, `KUrlRequesterDialog`, `KUrlComboBox`, `KUrlCompletion`, `KShellCompletion`, `KOpenWithDialog`, `KPropertiesDialog`, `FileUndoManager`, `DeleteOrTrashJob`, `DropJob`, `PasteJob`, `RenameDialog`, `SkipDialog`, `JobUiDelegate` |
| `kiofilewidgets` | `KF6KIOFileWidgets` | `KFileWidget`, `KDirOperator`, `KDirSortFilterProxyModel`, `KFilePlacesModel`, `KFilePlacesView`, `KUrlNavigator`, `KFileFilterCombo`, `KFilePreviewGenerator`, `KNewFileMenu`, `KFileCustomDialog`, `KImageFilePreview` |

Total: **109 classes**, **149 namespace free functions**, **1,362 bound constructors/methods/functions**, **52 Go-subclassable classes**, **0 open items** in [COVERAGE.md](COVERAGE.md).

## Usage with a Qt host (e.g. Qute)

`gokio` does not create `QApplication`. Once your Qt host has started `QApplication` on the main thread, call `gokio.Attach()` once on the GUI thread so `gokio`'s runtime hooks into Qt's event loop:

```go
package main

import (
	"fmt"

	"github.com/nomad-software/gokio"
	"github.com/nomad-software/gokio/kcoreaddons"
	"github.com/nomad-software/gokio/kiocore"
)

func runOnQtGUIThread() {
	gokio.Attach()

	job := kiocore.StatFull("file:///etc/hosts", kiocore.HideProgressInfo)
	job.OnResult(func(j *kcoreaddons.KJob) {
		if j.Error() != 0 {
			fmt.Println("error:", j.ErrorString())
			return
		}
		entry := job.StatResult()
		item := kiocore.NewKFileItemWithUDSEntry(entry, "file:///etc/hosts")
		fmt.Printf("%s (%d bytes)\n", item.Name(), item.Size())
	})
}
```

To embed a KIO widget (such as `kiowidgets.KUrlRequester` or `kiofilewidgets.KFileWidget`) inside a Qt parent widget owned by Qute, pass the parent's raw pointer (`parentWidget.Ptr()`):

```go
req := kiowidgets.NewKUrlRequester(parentWidget.Ptr()) // Parented to parentWidget
req.OnUrlSelected(func(url string) {
	fmt.Println("selected:", url)
})
```

## Ownership Model

Every wrapped KIO/KF6 handle has one of four runtime states (identical to Qute):

| State | Who frees it | GC cleanup | `Delete()` |
| --- | --- | --- | --- |
| `Owned` | Go (GC cleanup or `Delete()`) | yes | yes |
| `Parented` | Qt parent / container / auto-delete KIO job | no | yes |
| `Borrowed` | KIO singleton or external owner | no | panics |
| `Dead` | already destroyed | no | idempotent |

- Auto-deleting KIO job factories (`kiocore.Stat`, `kiocore.ListDir`, `kiocore.Copy`, `kiocore.StoredGet`, etc.) return `Parented`: Go GC will never cancel a running job mid-flight, `QObject::destroyed` marks the handle `Dead` when KIO finishes and deletes the job, and `Delete()` remains safe if you disable auto-delete.
- Value classes (`KFileItem`, `UDSEntry`, `KACL`, `KFileFilter`, `AuthInfo`, etc.) are heap copies in `Owned` handles freed by GC or `Delete()`.
- Qt value/primitive marshalling requires no Qt bindings: `QString`/`QUrl` → `string`, `QByteArray` → `[]byte`, `QStringList`/`QList<QUrl>` → `[]string`, `QDateTime` → `time.Time`, `KIO::MetaData` → `map[string]string`, `KFileItemList` → `[]*KFileItem`, Qt/KF6 flags → `int64`, and Qt object pointers → `unsafe.Pointer`.

## Standalone C11 and Lumen Export

`cmd/kiogen` can emit standalone C11/C++17 shims (`libkioc`) and standalone Lumen bindings (`kio.*`), with zero dependency on `qt6c` or `qt6`:

```sh
# Emit standalone C11 headers, C++17 shims, runtime (kioc_rt), and CMakeLists.txt
go run ./cmd/kiogen -root . -c-out /path/to/kioc

# Emit standalone Lumen library modules (rt.lm, mod.lm, <pkg>_types.lm, <pkg>/*.lm)
go run ./cmd/kiogen -root . -lumen-out /path/to/lumen/libs/kio

# Optional comma-separated module filter
go run ./cmd/kiogen -root . -c-out /path/to/kioc -lumen-out /path/to/kio -modules kcoreaddons,kiocore
```

## Building & Testing

Requirements: Go 1.26+, C++17 compiler, Qt 6 (`Qt6Core`, `Qt6Gui`, `Qt6Widgets`, `Qt6Xml`, `Qt6Network`, `Qt6DBus`), and KDE Frameworks 6 (`KF6CoreAddons`, `KF6KIO` 6.33+).

```sh
go test ./...                           # all unit, ownership, layout, and KIO integration tests (headless)
go test -tags gokio_debug ./...         # extra Go-side GUI-thread & call-site checks
go generate ./kcoreaddons               # regenerate bindings + COVERAGE.md from spec/
go vet ./... && gofmt -l .
```

To re-extract `spec/ir/*.json` when upgrading to a newer KF6/KIO release (pure Go + `libclang`, no Python):

```sh
go run -tags irgen ./cmd/irgen -kf6-include /usr/include/KF6 -qt-include /usr/include/qt6 -out spec/ir
```
