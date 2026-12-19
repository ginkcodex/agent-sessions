//go:build linux && desktop

#include <gtk/gtk.h>
#ifdef GDK_WINDOWING_WAYLAND
#include <gdk/wayland/gdkwayland.h>
#endif

static char *linux_wayland_app_id = NULL;

static void set_wayland_app_id(GtkWidget *widget) {
	if (widget == NULL || linux_wayland_app_id == NULL || linux_wayland_app_id[0] == '\0') {
		return;
	}
	if (!GTK_IS_NATIVE(widget)) {
		return;
	}
#ifdef GDK_WINDOWING_WAYLAND
	GdkSurface *surface = gtk_native_get_surface(GTK_NATIVE(widget));
	if (surface != NULL && GDK_IS_WAYLAND_TOPLEVEL(surface)) {
		gdk_wayland_toplevel_set_application_id(GDK_TOPLEVEL(surface), linux_wayland_app_id);
	}
#else
	(void)widget;
#endif
}

static void on_window_realize(GtkWidget *widget, gpointer user_data) {
	(void)user_data;
	set_wayland_app_id(widget);
}

static void attach_window_app_id(GtkWidget *widget) {
	if (widget == NULL || !GTK_IS_WINDOW(widget)) {
		return;
	}
	if (gtk_widget_get_realized(widget)) {
		set_wayland_app_id(widget);
	}
	if (g_object_get_data(G_OBJECT(widget), "agent-sessions-app-id") == NULL) {
		g_object_set_data(G_OBJECT(widget), "agent-sessions-app-id", GINT_TO_POINTER(1));
		g_signal_connect(widget, "realize", G_CALLBACK(on_window_realize), NULL);
		g_signal_connect_after(widget, "map", G_CALLBACK(on_window_realize), NULL);
	}
}

static void on_window_added(GtkApplication *app, GtkWindow *window, gpointer user_data) {
	(void)app;
	(void)user_data;
	attach_window_app_id(GTK_WIDGET(window));
}

static void remember_app_id(const char *app_id) {
	if (app_id == NULL || app_id[0] == '\0') {
		return;
	}
	if (g_strcmp0(linux_wayland_app_id, app_id) != 0) {
		g_free(linux_wayland_app_id);
		linux_wayland_app_id = g_strdup(app_id);
	}
}

// Called on GTK's main thread. Sets the themed default window icon name and
// ensures every GtkApplicationWindow reports app_id on Wayland even when
// g_set_prgname() keeps linuxProgramName for WebKit localStorage compatibility.
void setup_linux_app_identity(const char *app_id) {
	if (app_id == NULL || app_id[0] == '\0') {
		return;
	}
	remember_app_id(app_id);
	gtk_window_set_default_icon_name(linux_wayland_app_id);

	GApplication *gapp = g_application_get_default();
	if (gapp == NULL || !GTK_IS_APPLICATION(gapp)) {
		return;
	}
	GtkApplication *app = GTK_APPLICATION(gapp);
	if (g_object_get_data(G_OBJECT(app), "agent-sessions-app-id-hooked") == NULL) {
		g_object_set_data(G_OBJECT(app), "agent-sessions-app-id-hooked", GINT_TO_POINTER(1));
		g_signal_connect(app, "window-added", G_CALLBACK(on_window_added), NULL);
	}
	for (GList *l = gtk_application_get_windows(app); l != NULL; l = l->next) {
		attach_window_app_id(GTK_WIDGET(l->data));
	}
}

// Called on GTK's main thread for a specific window as a fallback if it was
// created before setup_linux_app_identity hooked window-added.
void apply_linux_window_app_id(void *native, const char *app_id) {
	if (native == NULL || !GTK_IS_WINDOW(native)) {
		return;
	}
	if (linux_wayland_app_id == NULL) {
		remember_app_id(app_id);
	}
	attach_window_app_id(GTK_WIDGET(native));
}
