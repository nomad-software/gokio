// Command irgen parses KDE Frameworks 6 KIO (and KCoreAddons job base) headers
// using libclang and writes the checked-in JSON IR under spec/ir/.
//
// Regular builds and cmd/kiogen do not require libclang or KF6 headers. To
// regenerate the IR for a new KF6/KIO release, run:
//
//	go run -tags irgen ./cmd/irgen -kf6-include /usr/include/KF6 -qt-include /usr/include/qt6 -out spec/ir
package main
