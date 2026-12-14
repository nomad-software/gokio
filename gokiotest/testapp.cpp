#include "testapp.h"

#include <QtCore/QCoreApplication>
#include <QtGui/QGuiApplication>
#include <QtWidgets/QApplication>

#include <cstring>
#include <vector>

static int gokiotest_argc = 0;
static std::vector<char *> gokiotest_argv;

extern "C" void gokiotest_app_create(int argc, char **argv) {
    if (QCoreApplication::instance()) {
        return;
    }
    gokiotest_argc = argc;
    gokiotest_argv.clear();
    gokiotest_argv.reserve(size_t(argc) + 1);
    for (int i = 0; i < argc; i++) {
        size_t n = std::strlen(argv[i]);
        char *copy = new char[n + 1];
        std::memcpy(copy, argv[i], n + 1);
        gokiotest_argv.push_back(copy);
    }
    gokiotest_argv.push_back(nullptr);
    new QApplication(gokiotest_argc, gokiotest_argv.data());
}

extern "C" int gokiotest_app_exec(void) {
    return QCoreApplication::exec();
}

extern "C" void gokiotest_app_exit(int code) {
    QCoreApplication::exit(code);
}

extern "C" void gokiotest_app_process_events(void) {
    QCoreApplication::processEvents();
}

extern "C" void gokiotest_app_set_quit_on_last_window_closed(bool quit) {
    QGuiApplication::setQuitOnLastWindowClosed(quit);
    QCoreApplication::setQuitLockEnabled(quit);
}
