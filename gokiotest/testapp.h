#ifndef GOKIOTEST_APP_H
#define GOKIOTEST_APP_H

#include <stdbool.h>

#ifdef __cplusplus
extern "C" {
#endif

void gokiotest_app_create(int argc, char **argv);
int gokiotest_app_exec(void);
void gokiotest_app_exit(int code);
void gokiotest_app_process_events(void);
void gokiotest_app_set_quit_on_last_window_closed(bool quit);

#ifdef __cplusplus
}
#endif

#endif
