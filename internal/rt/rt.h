// C interface of the gokio runtime shim. Only plain C types cross this line.
#ifndef GOKIO_RT_H
#define GOKIO_RT_H

#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

void gokio_rt_init(void);
bool gokio_rt_is_gui_thread(void);
bool gokio_rt_app_exists(void);
// Queue a call to gokio_rt_run(id) on the GUI thread. Returns false if there
// is no application object to post to.
bool gokio_rt_post(uintptr_t id);
// Queue one drain of the cleanup queue on the GUI thread.
bool gokio_rt_post_drain(void);
// Connect QObject::destroyed of obj to gokio_rt_destroyed(obj).
void gokio_rt_watch(void *obj);
bool gokio_rt_has_parent(void *obj);
// True while obj's destructor runs (QObjectData::wasDeleted).
bool gokio_rt_dying(void *obj);
// The topmost QObject ancestor of obj (obj itself when it has no parent).
void *gokio_rt_root(void *obj);
// The watched objects in obj's subtree, obj included, as a malloc'd array.
void **gokio_rt_subtree(void *obj, ptrdiff_t *n);
const char *gokio_rt_class_name(void *obj);
void gokio_rt_delete_qobject(void *obj);
void gokio_rt_disconnect(void *conn);
void gokio_rt_free_connection(void *conn);
// Install the application event filter (visibility pins and reparenting).
void gokio_rt_install_filter(void);
// Run a nested event loop until the application quits.
void gokio_rt_nested_loop(void);

#ifdef __cplusplus
}
#endif

#endif
