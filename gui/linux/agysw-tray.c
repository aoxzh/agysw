/*
 * agysw-tray (Linux) — Native GTK3 + Ayatana AppIndicator3 system tray & switcher panel.
 * Drives the local `agysw` CLI (`state --json`, `use`, `capture`, `add`, `update`, `watch-once`)
 * with zero Electron / WebView bloat.
 */

#include <gtk/gtk.h>
#include <libayatana-appindicator/app-indicator.h>
#include <ctype.h>
#include <stdbool.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/wait.h>
#include <unistd.h>

#define MAX_ACCOUNTS 32

typedef struct {
    char id[128];
    char email[256];
    char alias[128];
    char auth_method[32];
    char project_id[128];
} Account;

typedef struct {
    char version[32];
    char lang[16];
    char config_dir[512];
    char live_id[128];
    char live_email[256];
    bool live_unknown;
    char pinned_id[128];
    bool keep_pinned;
    bool relaunch_desktop;
    bool mask_emails;
    char language_pref[16];
    bool desktop_installed;
    bool desktop_running;
    Account accounts[MAX_ACCOUNTS];
    int account_count;
} AppState;

typedef struct {
    bool available;
    char current_version[32];
    char latest_version[32];
} UpdateInfo;

static AppIndicator *g_indicator = NULL;
static GtkWidget *g_window = NULL;
static GtkWidget *g_content_box = NULL;
static AppState g_state;
static bool g_state_loaded = false;
static char g_load_error[256] = "";
static UpdateInfo g_update;
static char g_cli_path[512] = "agysw";
static char g_self_path[512] = "agysw-tray";
static char g_icon_path[512] = "";

static bool is_zh(void) {
    return strcmp(g_state.lang, "zh") == 0;
}

static const char *tr(const char *en, const char *zh) {
    return is_zh() ? zh : en;
}

static void resolve_paths(const char *argv0) {
    char exe[512];
    ssize_t n = readlink("/proc/self/exe", exe, sizeof(exe) - 1);
    if (n > 0) {
        exe[n] = '\0';
        snprintf(g_self_path, sizeof(g_self_path), "%s", exe);
        char *slash = strrchr(exe, '/');
        if (slash) {
            *slash = '\0';
            char cand[512];
            snprintf(cand, sizeof(cand), "%s/agysw", exe);
            if (access(cand, X_OK) == 0) {
                snprintf(g_cli_path, sizeof(g_cli_path), "%s", cand);
            }
            snprintf(cand, sizeof(cand), "%s/icon.png", exe);
            if (access(cand, R_OK) == 0) {
                snprintf(g_icon_path, sizeof(g_icon_path), "%s", cand);
            }
        }
    } else if (argv0) {
        snprintf(g_self_path, sizeof(g_self_path), "%s", argv0);
    }
    if (g_icon_path[0] == '\0') {
        const char *fallbacks[] = {
            "/usr/share/icons/hicolor/256x256/apps/agysw.png",
            "/usr/share/pixmaps/agysw.png",
            NULL
        };
        for (int i = 0; fallbacks[i]; i++) {
            if (access(fallbacks[i], R_OK) == 0) {
                snprintf(g_icon_path, sizeof(g_icon_path), "%s", fallbacks[i]);
                break;
            }
        }
    }
}

static void mask_email(const char *email, char *out, size_t out_sz) {
    const char *at = strrchr(email, '@');
    if (!at || at == email) {
        snprintf(out, out_sz, "%s", email);
        return;
    }
    size_t local_len = (size_t)(at - email);
    if (local_len <= 2) {
        snprintf(out, out_sz, "%.1s*****%s", email, at);
    } else if (local_len <= 4) {
        snprintf(out, out_sz, "%.1s*****%c%s", email, email[local_len - 1], at);
    } else {
        snprintf(out, out_sz, "%.2s*****%.2s%s", email, email + local_len - 2, at);
    }
}

static char *run_cli(const char *const argv[], int *exit_code, char **err_out) {
    gchar *stdout_buf = NULL;
    gchar *stderr_buf = NULL;
    gint status = 0;
    GError *err = NULL;

    gboolean ok = g_spawn_sync(
        NULL, (gchar **)argv, NULL,
        G_SPAWN_SEARCH_PATH,
        NULL, NULL,
        &stdout_buf, &stderr_buf, &status, &err
    );
    if (err_out) {
        if (!ok && err && err->message) {
            *err_out = g_strdup(err->message);
        } else if (stderr_buf && stderr_buf[0] != '\0') {
            *err_out = stderr_buf;
            stderr_buf = NULL;
        } else {
            *err_out = NULL;
        }
    }
    if (err) g_error_free(err);
    if (stderr_buf) g_free(stderr_buf);
    if (exit_code) {
        *exit_code = ok ? WEXITSTATUS(status) : -1;
    }
    return stdout_buf;
}

/* Minimal, zero-dependency JSON field extractors for agysw's well-formed JSON output. */
static bool json_get_string(const char *json, const char *key, char *out, size_t out_sz) {
    char pat[128];
    snprintf(pat, sizeof(pat), "\"%s\"", key);
    const char *p = strstr(json, pat);
    if (!p) return false;
    p += strlen(pat);
    while (*p && (*p == ' ' || *p == '\t' || *p == ':' || *p == '\n' || *p == '\r')) p++;
    if (*p != '"') return false;
    p++;
    size_t i = 0;
    while (*p && *p != '"' && i + 1 < out_sz) {
        if (*p == '\\' && p[1]) {
            p++;
        }
        out[i++] = *p++;
    }
    out[i] = '\0';
    return true;
}

static bool json_get_bool(const char *json, const char *key, bool fallback) {
    char pat[128];
    snprintf(pat, sizeof(pat), "\"%s\"", key);
    const char *p = strstr(json, pat);
    if (!p) return fallback;
    p += strlen(pat);
    while (*p && (*p == ' ' || *p == '\t' || *p == ':' || *p == '\n' || *p == '\r')) p++;
    if (strncmp(p, "true", 4) == 0) return true;
    if (strncmp(p, "false", 5) == 0) return false;
    return fallback;
}

static void parse_state_json(const char *json) {
    memset(&g_state, 0, sizeof(g_state));
    snprintf(g_state.version, sizeof(g_state.version), "0.2.3");
    snprintf(g_state.lang, sizeof(g_state.lang), "en");
    g_state.keep_pinned = true;
    g_state.relaunch_desktop = true;
    g_state.mask_emails = true;

    if (!json) return;

    json_get_string(json, "version", g_state.version, sizeof(g_state.version));
    json_get_string(json, "lang", g_state.lang, sizeof(g_state.lang));
    json_get_string(json, "config_dir", g_state.config_dir, sizeof(g_state.config_dir));
    json_get_string(json, "live_id", g_state.live_id, sizeof(g_state.live_id));
    json_get_string(json, "live_email", g_state.live_email, sizeof(g_state.live_email));
    g_state.live_unknown = json_get_bool(json, "live_unknown", false);
    json_get_string(json, "pinned_id", g_state.pinned_id, sizeof(g_state.pinned_id));
    g_state.keep_pinned = json_get_bool(json, "keep_pinned", true);
    g_state.relaunch_desktop = json_get_bool(json, "relaunch_desktop", true);
    g_state.mask_emails = json_get_bool(json, "mask_emails", true);
    json_get_string(json, "language", g_state.language_pref, sizeof(g_state.language_pref));
    g_state.desktop_installed = json_get_bool(json, "desktop_installed", false);
    g_state.desktop_running = json_get_bool(json, "desktop_running", false);

    const char *arr = strstr(json, "\"accounts\"");
    if (!arr) return;
    arr = strchr(arr, '[');
    if (!arr) return;
    const char *p = arr + 1;
    while (*p && g_state.account_count < MAX_ACCOUNTS) {
        const char *obj_start = strchr(p, '{');
        if (!obj_start) break;
        const char *obj_end = strchr(obj_start, '}');
        if (!obj_end) break;
        size_t len = (size_t)(obj_end - obj_start + 1);
        char *obj = malloc(len + 1);
        if (!obj) break;
        memcpy(obj, obj_start, len);
        obj[len] = '\0';

        Account *a = &g_state.accounts[g_state.account_count];
        json_get_string(obj, "id", a->id, sizeof(a->id));
        json_get_string(obj, "email", a->email, sizeof(a->email));
        json_get_string(obj, "alias", a->alias, sizeof(a->alias));
        json_get_string(obj, "auth_method", a->auth_method, sizeof(a->auth_method));
        json_get_string(obj, "project_id", a->project_id, sizeof(a->project_id));
        if (a->id[0] != '\0') {
            g_state.account_count++;
        }
        free(obj);
        p = obj_end + 1;
    }
}

static void refresh_state(void);
static void rebuild_ui(void);
static void rebuild_tray_menu(void);

static void show_info_dialog(const char *title, const char *msg) {
    GtkWidget *d = gtk_message_dialog_new(
        g_window ? GTK_WINDOW(g_window) : NULL,
        GTK_DIALOG_MODAL, GTK_MESSAGE_INFO, GTK_BUTTONS_OK, "%s", msg
    );
    gtk_window_set_title(GTK_WINDOW(d), title);
    gtk_dialog_run(GTK_DIALOG(d));
    gtk_widget_destroy(d);
}

static void show_error_dialog(const char *title, const char *msg) {
    GtkWidget *d = gtk_message_dialog_new(
        g_window ? GTK_WINDOW(g_window) : NULL,
        GTK_DIALOG_MODAL, GTK_MESSAGE_WARNING, GTK_BUTTONS_OK, "%s",
        (msg && msg[0]) ? msg : tr("Operation failed.", "操作失败。")
    );
    gtk_window_set_title(GTK_WINDOW(d), title);
    gtk_dialog_run(GTK_DIALOG(d));
    gtk_widget_destroy(d);
}

static void do_switch_id(const char *id) {
    char id_copy[128];
    snprintf(id_copy, sizeof(id_copy), "%s", id);
    const char *argv[] = {g_cli_path, "use", id_copy, NULL};
    int code = 0;
    char *err_msg = NULL;
    char *out = run_cli(argv, &code, &err_msg);
    if (code != 0) {
        show_error_dialog(tr("Switch Failed", "切换失败"), err_msg ? err_msg : out);
    }
    if (out) g_free(out);
    if (err_msg) g_free(err_msg);
    refresh_state();
}

static void on_switch_clicked(GtkWidget *widget, gpointer data) {
    (void)widget;
    const char *id = (const char *)data;
    if (id) do_switch_id(id);
}

static void on_capture_clicked(GtkWidget *widget, gpointer data) {
    (void)widget;
    (void)data;
    const char *argv[] = {g_cli_path, "capture", NULL};
    int code = 0;
    char *err_msg = NULL;
    char *out = run_cli(argv, &code, &err_msg);
    if (code != 0) {
        show_error_dialog(tr("Capture Failed", "导入失败"), err_msg ? err_msg : out);
    }
    if (out) g_free(out);
    if (err_msg) g_free(err_msg);
    refresh_state();
}

static void on_add_clicked(GtkWidget *widget, gpointer data) {
    (void)widget;
    (void)data;
    /* Launch an available Linux terminal emulator running `agysw add`. */
    const char *terms[][4] = {
        {"x-terminal-emulator", "-e", g_cli_path, "add"},
        {"gnome-terminal", "--", g_cli_path, "add"},
        {"konsole", "-e", g_cli_path, "add"},
        {"xfce4-terminal", "-e", g_cli_path, "add"},
        {"kitty", g_cli_path, "add", NULL},
        {"alacritty", "-e", g_cli_path, "add"},
    };
    for (size_t i = 0; i < sizeof(terms) / sizeof(terms[0]); i++) {
        char *found = g_find_program_in_path(terms[i][0]);
        if (found) {
            g_free(found);
            gchar *cmd[5] = {
                (gchar *)terms[i][0],
                (gchar *)terms[i][1],
                (gchar *)terms[i][2],
                (gchar *)terms[i][3],
                NULL
            };
            g_spawn_async(NULL, cmd, NULL, G_SPAWN_SEARCH_PATH, NULL, NULL, NULL, NULL);
            return;
        }
    }
    show_info_dialog("agysw", tr("Run `agysw add` in your terminal to add a new account via official agy.", "请在终端运行 `agysw add` 启动官方 agy 添加新账号。"));
}

static void on_alias_clicked(GtkWidget *widget, gpointer data) {
    (void)widget;
    int idx = GPOINTER_TO_INT(data);
    if (idx < 0 || idx >= g_state.account_count) return;
    Account *a = &g_state.accounts[idx];

    GtkWidget *dlg = gtk_dialog_new_with_buttons(
        tr("Set Alias", "设置别名"),
        g_window ? GTK_WINDOW(g_window) : NULL,
        GTK_DIALOG_MODAL,
        tr("Cancel", "取消"), GTK_RESPONSE_CANCEL,
        tr("Save", "保存"), GTK_RESPONSE_ACCEPT,
        NULL
    );
    GtkWidget *area = gtk_dialog_get_content_area(GTK_DIALOG(dlg));
    GtkWidget *entry = gtk_entry_new();
    gtk_entry_set_text(GTK_ENTRY(entry), a->alias);
    gtk_box_pack_start(GTK_BOX(area), entry, FALSE, FALSE, 8);
    gtk_widget_show_all(dlg);

    if (gtk_dialog_run(GTK_DIALOG(dlg)) == GTK_RESPONSE_ACCEPT) {
        const char *val = gtk_entry_get_text(GTK_ENTRY(entry));
        const char *argv[] = {g_cli_path, "alias", a->id, (val && val[0]) ? val : "--clear", NULL};
        int code = 0;
        char *err_msg = NULL;
        char *out = run_cli(argv, &code, &err_msg);
        if (code != 0) {
            show_error_dialog(tr("Alias Update Failed", "设置别名失败"), err_msg ? err_msg : out);
        }
        if (out) g_free(out);
        if (err_msg) g_free(err_msg);
        refresh_state();
    }
    gtk_widget_destroy(dlg);
}

static void on_remove_clicked(GtkWidget *widget, gpointer data) {
    (void)widget;
    int idx = GPOINTER_TO_INT(data);
    if (idx < 0 || idx >= g_state.account_count) return;
    Account *a = &g_state.accounts[idx];

    GtkWidget *dlg = gtk_message_dialog_new(
        g_window ? GTK_WINDOW(g_window) : NULL,
        GTK_DIALOG_MODAL, GTK_MESSAGE_QUESTION, GTK_BUTTONS_YES_NO,
        "%s", tr("Remove this saved account from agysw?\nYour live official session will not be signed out.", "确定从 agysw 移除该账号吗？\n不会登出官方客户端当前的会话。")
    );
    if (gtk_dialog_run(GTK_DIALOG(dlg)) == GTK_RESPONSE_YES) {
        const char *argv[] = {g_cli_path, "rm", a->id, NULL};
        int code = 0;
        char *err_msg = NULL;
        char *out = run_cli(argv, &code, &err_msg);
        if (code != 0) {
            show_error_dialog(tr("Remove Failed", "移除失败"), err_msg ? err_msg : out);
        }
        if (out) g_free(out);
        if (err_msg) g_free(err_msg);
        refresh_state();
    }
    gtk_widget_destroy(dlg);
}

static void check_updates(bool interactive) {
    const char *argv[] = {g_cli_path, "update", "--check", "--json", NULL};
    int code = 0;
    char *err_msg = NULL;
    char *out = run_cli(argv, &code, &err_msg);
    if (!out || code != 0) {
        if (interactive) {
            show_error_dialog("agysw", err_msg ? err_msg : tr("Failed to check GitHub Releases.", "检查 GitHub 新版本失败。"));
        }
        if (out) g_free(out);
        if (err_msg) g_free(err_msg);
        return;
    }
    if (err_msg) g_free(err_msg);
    g_update.available = json_get_bool(out, "available", false);
    json_get_string(out, "current_version", g_update.current_version, sizeof(g_update.current_version));
    json_get_string(out, "latest_version", g_update.latest_version, sizeof(g_update.latest_version));
    g_free(out);

    rebuild_ui();
    rebuild_tray_menu();

    if (!interactive) return;
    if (!g_update.available) {
        char msg[160];
        snprintf(msg, sizeof(msg), tr("Already up to date (v%s).", "当前已是最新版本 (v%s)。"), g_update.current_version);
        show_info_dialog("agysw", msg);
        return;
    }

    char prompt[384];
    snprintf(prompt, sizeof(prompt),
        tr("A new version v%s is available (current: v%s).\n\nDownload from GitHub Releases, verify SHA-256, and update seamlessly now?\nYour saved accounts and logins will not be affected.",
           "发现新版本 v%s（当前: v%s）。\n\n是否从 GitHub Releases 下载、校验 SHA-256 并立即无感更新重启？\n您已保存的账号和登录凭证不会受任何影响。"),
        g_update.latest_version, g_update.current_version);

    GtkWidget *dlg = gtk_message_dialog_new(
        g_window ? GTK_WINDOW(g_window) : NULL,
        GTK_DIALOG_MODAL, GTK_MESSAGE_QUESTION, GTK_BUTTONS_YES_NO,
        "%s", prompt
    );
    gtk_window_set_title(GTK_WINDOW(dlg), tr("Update agysw", "更新 agysw"));
    gint resp = gtk_dialog_run(GTK_DIALOG(dlg));
    gtk_widget_destroy(dlg);
    if (resp != GTK_RESPONSE_YES) return;

    const char *upd_argv[] = {g_cli_path, "update", "--yes", NULL};
    int ucode = 0;
    char *uerr = NULL;
    char *uout = run_cli(upd_argv, &ucode, &uerr);
    if (ucode == 0) {
        if (uout) g_free(uout);
        if (uerr) g_free(uerr);
        char *relaunch[] = {g_self_path, NULL};
        execv(g_self_path, relaunch);
    } else {
        show_error_dialog("agysw", uerr ? uerr : tr("Seamless update failed. Run `agysw update` in terminal for details.", "无感更新失败，请在终端运行 `agysw update` 查看详情。"));
        if (uout) g_free(uout);
        if (uerr) g_free(uerr);
    }
}

static void on_update_clicked(GtkWidget *w, gpointer data) {
    (void)w;
    (void)data;
    check_updates(true);
}

static void on_toggle_setting(GtkWidget *w, gpointer data) {
    (void)w;
    const char *key = (const char *)data;
    bool next = false;
    if (strcmp(key, "relaunch_desktop") == 0) next = !g_state.relaunch_desktop;
    else if (strcmp(key, "keep_pinned") == 0) next = !g_state.keep_pinned;
    else if (strcmp(key, "mask_emails") == 0) next = !g_state.mask_emails;
    const char *argv[] = {g_cli_path, "config", "set", key, next ? "true" : "false", NULL};
    int code = 0;
    char *err_msg = NULL;
    char *out = run_cli(argv, &code, &err_msg);
    if (code != 0) {
        show_error_dialog(tr("Setting Failed", "保存设置失败"), err_msg ? err_msg : out);
    }
    if (out) g_free(out);
    if (err_msg) g_free(err_msg);
    refresh_state();
}

static void on_toggle_lang(GtkWidget *w, gpointer data) {
    (void)w;
    (void)data;
    const char *next = is_zh() ? "en" : "zh";
    const char *argv[] = {g_cli_path, "config", "set", "language", next, NULL};
    int code = 0;
    char *err_msg = NULL;
    char *out = run_cli(argv, &code, &err_msg);
    if (code != 0) {
        show_error_dialog(tr("Language Failed", "切换语言失败"), err_msg ? err_msg : out);
    }
    if (out) g_free(out);
    if (err_msg) g_free(err_msg);
    refresh_state();
}

static void on_retry_clicked(GtkWidget *w, gpointer data) {
    (void)w;
    (void)data;
    refresh_state();
}

static void on_open_window(GtkWidget *w, gpointer data) {
    (void)w;
    (void)data;
    refresh_state();
    gtk_widget_show_all(g_window);
    gtk_window_present(GTK_WINDOW(g_window));
}

static gboolean on_window_delete(GtkWidget *w, GdkEvent *e, gpointer data) {
    (void)e;
    (void)data;
    gtk_widget_hide(w);
    return TRUE;
}

static void on_quit(GtkWidget *w, gpointer data) {
    (void)w;
    (void)data;
    gtk_main_quit();
}

static void rebuild_tray_menu(void) {
    if (!g_indicator) return;
    GtkWidget *menu = gtk_menu_new();

    GtkWidget *open_item = gtk_menu_item_new_with_label(tr("Open Antigravity Switcher", "打开 Antigravity 切换面板"));
    g_signal_connect(open_item, "activate", G_CALLBACK(on_open_window), NULL);
    gtk_menu_shell_append(GTK_MENU_SHELL(menu), open_item);
    gtk_menu_shell_append(GTK_MENU_SHELL(menu), gtk_separator_menu_item_new());

    for (int i = 0; i < g_state.account_count; i++) {
        Account *a = &g_state.accounts[i];
        bool active = strcmp(a->id, g_state.live_id) == 0;
        char email_disp[256];
        if (g_state.mask_emails) mask_email(a->email, email_disp, sizeof(email_disp));
        else snprintf(email_disp, sizeof(email_disp), "%s", a->email);

        char label[384];
        if (a->alias[0]) {
            snprintf(label, sizeof(label), "%s%s (%s)", active ? "✓ " : "   ", a->alias, email_disp);
        } else {
            snprintf(label, sizeof(label), "%s%s", active ? "✓ " : "   ", email_disp);
        }
        GtkWidget *item = gtk_menu_item_new_with_label(label);
        g_signal_connect(item, "activate", G_CALLBACK(on_switch_clicked), a->id);
        gtk_menu_shell_append(GTK_MENU_SHELL(menu), item);
    }

    gtk_menu_shell_append(GTK_MENU_SHELL(menu), gtk_separator_menu_item_new());

    GtkWidget *cap_item = gtk_menu_item_new_with_label(tr("Capture current account", "导入当前已登录账号"));
    g_signal_connect(cap_item, "activate", G_CALLBACK(on_capture_clicked), NULL);
    gtk_menu_shell_append(GTK_MENU_SHELL(menu), cap_item);

    GtkWidget *add_item = gtk_menu_item_new_with_label(tr("Add account (official agy)...", "添加新账号 (官方 agy)..."));
    g_signal_connect(add_item, "activate", G_CALLBACK(on_add_clicked), NULL);
    gtk_menu_shell_append(GTK_MENU_SHELL(menu), add_item);

    char upd_lbl[96];
    if (g_update.available) {
        snprintf(upd_lbl, sizeof(upd_lbl), tr("↑ Update to v%s...", "↑ 更新到 v%s..."), g_update.latest_version);
    } else {
        snprintf(upd_lbl, sizeof(upd_lbl), "%s", tr("Check for updates...", "检查更新..."));
    }
    GtkWidget *upd_item = gtk_menu_item_new_with_label(upd_lbl);
    g_signal_connect(upd_item, "activate", G_CALLBACK(on_update_clicked), NULL);
    gtk_menu_shell_append(GTK_MENU_SHELL(menu), upd_item);

    gtk_menu_shell_append(GTK_MENU_SHELL(menu), gtk_separator_menu_item_new());

    GtkWidget *quit_item = gtk_menu_item_new_with_label(tr("Quit agysw", "退出 agysw"));
    g_signal_connect(quit_item, "activate", G_CALLBACK(on_quit), NULL);
    gtk_menu_shell_append(GTK_MENU_SHELL(menu), quit_item);

    gtk_widget_show_all(menu);
    app_indicator_set_menu(g_indicator, GTK_MENU(menu));
}

static void rebuild_ui(void) {
    if (!g_content_box) return;
    GList *children = gtk_container_get_children(GTK_CONTAINER(g_content_box));
    for (GList *iter = children; iter != NULL; iter = g_list_next(iter)) {
        gtk_widget_destroy(GTK_WIDGET(iter->data));
    }
    g_list_free(children);

    /* Header */
    GtkWidget *hdr = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 10);
    if (g_icon_path[0]) {
        GdkPixbuf *pb = gdk_pixbuf_new_from_file_at_scale(g_icon_path, 34, 34, TRUE, NULL);
        if (pb) {
            gtk_box_pack_start(GTK_BOX(hdr), gtk_image_new_from_pixbuf(pb), FALSE, FALSE, 0);
            g_object_unref(pb);
        }
    }
    GtkWidget *title_box = gtk_box_new(GTK_ORIENTATION_VERTICAL, 2);
    GtkWidget *title = gtk_label_new(tr("Antigravity Accounts", "Antigravity 账号切换"));
    gtk_style_context_add_class(gtk_widget_get_style_context(title), "agysw-title");
    gtk_widget_set_halign(title, GTK_ALIGN_START);

    char sub_buf[128];
    snprintf(sub_buf, sizeof(sub_buf), "%d %s · %s",
        g_state.account_count,
        tr(g_state.account_count == 1 ? "account" : "accounts", "个账号"),
        g_state.desktop_running ? tr("Desktop running", "桌面端运行中") : tr("Desktop stopped", "桌面端未运行"));
    GtkWidget *sub = gtk_label_new(sub_buf);
    gtk_style_context_add_class(gtk_widget_get_style_context(sub), "agysw-sub");
    gtk_widget_set_halign(sub, GTK_ALIGN_START);
    gtk_box_pack_start(GTK_BOX(title_box), title, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(title_box), sub, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(hdr), title_box, TRUE, TRUE, 0);

    GtkWidget *lang_btn = gtk_button_new_with_label(is_zh() ? "EN" : "中文");
    gtk_style_context_add_class(gtk_widget_get_style_context(lang_btn), "agysw-sec-btn");
    g_signal_connect(lang_btn, "clicked", G_CALLBACK(on_toggle_lang), NULL);
    gtk_box_pack_end(GTK_BOX(hdr), lang_btn, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(g_content_box), hdr, FALSE, FALSE, 4);

    /* Account cards / load error / empty state */
    if (!g_state_loaded && g_load_error[0] != '\0') {
        GtkWidget *err_box = gtk_box_new(GTK_ORIENTATION_VERTICAL, 6);
        GtkWidget *err_lbl = gtk_label_new(tr("Failed to load account state", "读取账号状态失败"));
        gtk_style_context_add_class(gtk_widget_get_style_context(err_lbl), "agysw-card-title");
        GtkWidget *err_det = gtk_label_new(g_load_error);
        gtk_label_set_line_wrap(GTK_LABEL(err_det), TRUE);
        gtk_style_context_add_class(gtk_widget_get_style_context(err_det), "agysw-sub");
        GtkWidget *retry_btn = gtk_button_new_with_label(tr("Retry", "重试"));
        gtk_style_context_add_class(gtk_widget_get_style_context(retry_btn), "agysw-sec-btn");
        g_signal_connect(retry_btn, "clicked", G_CALLBACK(on_retry_clicked), NULL);
        gtk_box_pack_start(GTK_BOX(err_box), err_lbl, FALSE, FALSE, 0);
        gtk_box_pack_start(GTK_BOX(err_box), err_det, FALSE, FALSE, 0);
        gtk_box_pack_start(GTK_BOX(err_box), retry_btn, FALSE, FALSE, 4);
        gtk_box_pack_start(GTK_BOX(g_content_box), err_box, FALSE, FALSE, 6);
    } else if (g_state.account_count == 0) {
        GtkWidget *empty = gtk_label_new(tr("No saved accounts yet. Click Capture or + Add Account.", "暂无已保存账号，请点击「导入当前」或「+ 添加新账号」。"));
        gtk_style_context_add_class(gtk_widget_get_style_context(empty), "agysw-sub");
        gtk_widget_set_margin_top(empty, 14);
        gtk_widget_set_margin_bottom(empty, 14);
        gtk_box_pack_start(GTK_BOX(g_content_box), empty, FALSE, FALSE, 0);
    } else {
        GtkWidget *list_box = gtk_box_new(GTK_ORIENTATION_VERTICAL, 8);
        for (int i = 0; i < g_state.account_count; i++) {
            Account *a = &g_state.accounts[i];
            bool active = strcmp(a->id, g_state.live_id) == 0;
            char email_disp[256];
            if (g_state.mask_emails) mask_email(a->email, email_disp, sizeof(email_disp));
            else snprintf(email_disp, sizeof(email_disp), "%s", a->email);

            GtkWidget *card = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 8);
            gtk_style_context_add_class(gtk_widget_get_style_context(card), active ? "agysw-card-active" : "agysw-card");

            GtkWidget *info = gtk_box_new(GTK_ORIENTATION_VERTICAL, 2);
            GtkWidget *name_lbl = gtk_label_new(a->alias[0] ? a->alias : email_disp);
            gtk_style_context_add_class(gtk_widget_get_style_context(name_lbl), "agysw-card-title");
            gtk_widget_set_halign(name_lbl, GTK_ALIGN_START);
            GtkWidget *sub_lbl = gtk_label_new(a->alias[0] ? email_disp : (strcmp(a->auth_method, "gcp") == 0 ? "GCP PayGo" : tr("Personal", "个人账号")));
            gtk_style_context_add_class(gtk_widget_get_style_context(sub_lbl), "agysw-sub");
            gtk_widget_set_halign(sub_lbl, GTK_ALIGN_START);
            gtk_box_pack_start(GTK_BOX(info), name_lbl, FALSE, FALSE, 0);
            gtk_box_pack_start(GTK_BOX(info), sub_lbl, FALSE, FALSE, 0);
            gtk_box_pack_start(GTK_BOX(card), info, TRUE, TRUE, 0);

            if (active) {
                GtkWidget *pill = gtk_label_new(tr("✓ Active", "✓ 当前"));
                gtk_style_context_add_class(gtk_widget_get_style_context(pill), "agysw-pill-active");
                gtk_box_pack_end(GTK_BOX(card), pill, FALSE, FALSE, 0);
            } else {
                GtkWidget *sw_btn = gtk_button_new_with_label(tr("Switch", "切换"));
                gtk_style_context_add_class(gtk_widget_get_style_context(sw_btn), "agysw-switch-btn");
                g_signal_connect(sw_btn, "clicked", G_CALLBACK(on_switch_clicked), a->id);
                gtk_box_pack_end(GTK_BOX(card), sw_btn, FALSE, FALSE, 0);
            }

            GtkWidget *rm_btn = gtk_button_new_with_label("×");
            gtk_style_context_add_class(gtk_widget_get_style_context(rm_btn), "agysw-tiny-btn");
            g_signal_connect(rm_btn, "clicked", G_CALLBACK(on_remove_clicked), GINT_TO_POINTER(i));
            gtk_box_pack_end(GTK_BOX(card), rm_btn, FALSE, FALSE, 0);

            GtkWidget *al_btn = gtk_button_new_with_label("✎");
            gtk_style_context_add_class(gtk_widget_get_style_context(al_btn), "agysw-tiny-btn");
            g_signal_connect(al_btn, "clicked", G_CALLBACK(on_alias_clicked), GINT_TO_POINTER(i));
            gtk_box_pack_end(GTK_BOX(card), al_btn, FALSE, FALSE, 0);

            gtk_box_pack_start(GTK_BOX(list_box), card, FALSE, FALSE, 0);
        }
        if (g_state.account_count > 5) {
            GtkWidget *scroll = gtk_scrolled_window_new(NULL, NULL);
            gtk_scrolled_window_set_policy(GTK_SCROLLED_WINDOW(scroll), GTK_POLICY_NEVER, GTK_POLICY_AUTOMATIC);
            gtk_scrolled_window_set_propagate_natural_height(GTK_SCROLLED_WINDOW(scroll), TRUE);
            gtk_scrolled_window_set_max_content_height(GTK_SCROLLED_WINDOW(scroll), 320);
            gtk_container_add(GTK_CONTAINER(scroll), list_box);
            gtk_box_pack_start(GTK_BOX(g_content_box), scroll, FALSE, FALSE, 0);
        } else {
            gtk_box_pack_start(GTK_BOX(g_content_box), list_box, FALSE, FALSE, 0);
        }
    }

    /* Update available banner */
    if (g_update.available) {
        char ubuf[128];
        snprintf(ubuf, sizeof(ubuf), tr("↑ Update available: v%s — Click to update", "↑ 发现新版本 v%s — 点击无感更新"), g_update.latest_version);
        GtkWidget *ubtn = gtk_button_new_with_label(ubuf);
        gtk_style_context_add_class(gtk_widget_get_style_context(ubtn), "agysw-update-btn");
        g_signal_connect(ubtn, "clicked", G_CALLBACK(on_update_clicked), NULL);
        gtk_box_pack_start(GTK_BOX(g_content_box), ubtn, FALSE, FALSE, 2);
    }

    /* Toggles row */
    GtkWidget *opt_box = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 6);
    GtkWidget *chk_relaunch = gtk_check_button_new_with_label(tr("Relaunch Desktop", "重启桌面端"));
    gtk_toggle_button_set_active(GTK_TOGGLE_BUTTON(chk_relaunch), g_state.relaunch_desktop);
    g_signal_connect(chk_relaunch, "toggled", G_CALLBACK(on_toggle_setting), (gpointer)"relaunch_desktop");
    GtkWidget *chk_pin = gtk_check_button_new_with_label(tr("Pin account", "锁定账号"));
    gtk_toggle_button_set_active(GTK_TOGGLE_BUTTON(chk_pin), g_state.keep_pinned);
    g_signal_connect(chk_pin, "toggled", G_CALLBACK(on_toggle_setting), (gpointer)"keep_pinned");
    gtk_box_pack_start(GTK_BOX(opt_box), chk_relaunch, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(opt_box), chk_pin, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(g_content_box), opt_box, FALSE, FALSE, 2);

    /* Footer buttons */
    GtkWidget *ftr = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 8);
    GtkWidget *add_btn = gtk_button_new_with_label(tr("+ Add Account", "+ 添加新账号"));
    gtk_style_context_add_class(gtk_widget_get_style_context(add_btn), "agysw-primary-btn");
    g_signal_connect(add_btn, "clicked", G_CALLBACK(on_add_clicked), NULL);
    GtkWidget *cap_btn = gtk_button_new_with_label(tr("Capture", "导入当前"));
    gtk_style_context_add_class(gtk_widget_get_style_context(cap_btn), "agysw-sec-btn");
    g_signal_connect(cap_btn, "clicked", G_CALLBACK(on_capture_clicked), NULL);
    gtk_box_pack_start(GTK_BOX(ftr), add_btn, TRUE, TRUE, 0);
    gtk_box_pack_start(GTK_BOX(ftr), cap_btn, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(g_content_box), ftr, FALSE, FALSE, 2);

    GtkWidget *trust = gtk_label_new(tr("Offline Credential Engine · Zero Proxy · CLI & Desktop Sync", "凭据层纯离线 · 零反代 · 同步 CLI 与桌面端"));
    gtk_style_context_add_class(gtk_widget_get_style_context(trust), "agysw-micro");
    gtk_box_pack_start(GTK_BOX(g_content_box), trust, FALSE, FALSE, 0);

    gtk_widget_show_all(g_content_box);
}

static void refresh_state(void) {
    const char *argv[] = {g_cli_path, "state", "--json", NULL};
    int code = 0;
    char *err_msg = NULL;
    char *out = run_cli(argv, &code, &err_msg);
    if (out && code == 0) {
        parse_state_json(out);
        g_state_loaded = true;
        g_load_error[0] = '\0';
    } else {
        snprintf(g_load_error, sizeof(g_load_error), "%s",
            (err_msg && err_msg[0]) ? err_msg : tr("agysw CLI did not return valid state.", "agysw CLI 未返回有效状态。"));
    }
    if (out) g_free(out);
    if (err_msg) g_free(err_msg);
    rebuild_ui();
    rebuild_tray_menu();
}

static gboolean on_watch_tick(gpointer data) {
    (void)data;
    const char *argv[] = {g_cli_path, "watch-once", "--json", NULL};
    int code = 0;
    char *out = run_cli(argv, &code, NULL);
    if (out) {
        if (code == 0 && strstr(out, "\"Kind\"")) {
            refresh_state();
        }
        g_free(out);
    }
    return TRUE;
}

static gboolean on_initial_update_check(gpointer data) {
    (void)data;
    check_updates(false);
    return FALSE;
}

static void install_css(void) {
    const char *css =
        "window { background-color: #161922; color: #f3f6fb; }\n"
        ".agysw-title { font-size: 15px; font-weight: 700; color: #f3f6fb; }\n"
        ".agysw-card-title { font-size: 13px; font-weight: 600; color: #f3f6fb; }\n"
        ".agysw-sub { font-size: 11px; color: #9ca6bc; }\n"
        ".agysw-micro { font-size: 10px; color: #6a758c; }\n"
        ".agysw-card { background: #1f232f; border: 1px solid #2e3445; border-radius: 10px; padding: 10px 12px; }\n"
        ".agysw-card-active { background: #1a2740; border: 1.5px solid #3b82f6; border-radius: 10px; padding: 10px 12px; }\n"
        ".agysw-pill-active { background: #11362a; color: #34d399; border-radius: 99px; padding: 3px 10px; font-size: 11px; font-weight: 600; }\n"
        ".agysw-switch-btn { background: #1e3a6c; color: #93c5fd; border-radius: 99px; border: none; padding: 3px 10px; font-size: 11px; font-weight: 600; }\n"
        ".agysw-primary-btn { background: #2563eb; color: #ffffff; border-radius: 8px; border: none; padding: 7px 14px; font-weight: 600; }\n"
        ".agysw-sec-btn { background: #212634; color: #e2e8f0; border: 1px solid #363e52; border-radius: 8px; padding: 7px 12px; font-weight: 600; }\n"
        ".agysw-tiny-btn { background: transparent; color: #9ca6bc; border: none; padding: 2px 5px; }\n"
        ".agysw-update-btn { background: #11362a; color: #34d399; border: 1px solid #34d399; border-radius: 8px; padding: 6px 10px; font-weight: 600; }\n";
    GtkCssProvider *prov = gtk_css_provider_new();
    gtk_css_provider_load_from_data(prov, css, -1, NULL);
    gtk_style_context_add_provider_for_screen(gdk_screen_get_default(), GTK_STYLE_PROVIDER(prov), GTK_STYLE_PROVIDER_PRIORITY_APPLICATION);
    g_object_unref(prov);
}

int main(int argc, char **argv) {
    gtk_init(&argc, &argv);
    resolve_paths(argc > 0 ? argv[0] : "agysw-tray");
    install_css();

    g_window = gtk_window_new(GTK_WINDOW_TOPLEVEL);
    gtk_window_set_title(GTK_WINDOW(g_window), "agysw");
    gtk_window_set_default_size(GTK_WINDOW(g_window), 360, -1);
    gtk_window_set_resizable(GTK_WINDOW(g_window), FALSE);
    gtk_window_set_position(GTK_WINDOW(g_window), GTK_WIN_POS_CENTER);
    if (g_icon_path[0]) {
        gtk_window_set_icon_from_file(GTK_WINDOW(g_window), g_icon_path, NULL);
    }
    g_signal_connect(g_window, "delete-event", G_CALLBACK(on_window_delete), NULL);

    g_content_box = gtk_box_new(GTK_ORIENTATION_VERTICAL, 10);
    gtk_container_set_border_width(GTK_CONTAINER(g_content_box), 16);
    gtk_container_add(GTK_CONTAINER(g_window), g_content_box);

    const char *icon_ref = g_icon_path[0] ? g_icon_path : "application-x-executable";
    g_indicator = app_indicator_new("agysw-tray", icon_ref, APP_INDICATOR_CATEGORY_APPLICATION_STATUS);
    app_indicator_set_status(g_indicator, APP_INDICATOR_STATUS_ACTIVE);

    refresh_state();
    g_timeout_add_seconds(8, on_watch_tick, NULL);
    g_timeout_add_seconds(6, on_initial_update_check, NULL);

    gtk_main();
    return 0;
}
