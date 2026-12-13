#include "overture.hpp"
#include "ui.hpp"

#include <switch.h>
#include <algorithm>
#include <cmath>
#include <cstdio>
#include <cstring>
#include <functional>
#include <string>

using namespace overture;

namespace {

constexpr SplConfigItem kSplExosphereApiVersion = static_cast<SplConfigItem>(65000);
constexpr SplConfigItem kSplExosphereEmummcType = static_cast<SplConfigItem>(65007);

void refresh_status(const Config& cfg, SystemStatus& st) {
    st.switch_ip = get_switch_ip_string();
    st.hosts_path = get_target_hosts_path(cfg, st.is_emummc);
    st.conflicting_hosts_warning = check_conflicting_hosts_files(st.hosts_path);
    st.active_mode = detect_hosts_active_state(st.hosts_path, st.active_server_ip);
    st.blank_prodinfo_emummc = read_blank_prodinfo_value(cfg.target_nand);
    st.dns_debug_log_enabled = read_dns_debug_log_setting();

    st.ssl_patches_available = count_ips_files(join_path(st.base_dir, cfg.ssl_patches_dir));
    st.ssl_patches_installed = count_ips_files(SSL_PATCH_DEST_DIR);
    st.browser_patches_available = count_ips_files(join_path(st.base_dir, cfg.browser_patches_dir));
    st.browser_patches_installed = count_ips_files(BROWSER_PATCH_DEST_DIR);

    if (!st.ssl_build_id.empty()) {
        std::string hex64 = st.ssl_build_id + "000000000000000000000000";
        st.ssl_patch_matched = has_matching_ssl_patch(join_path(st.base_dir, cfg.ssl_patches_dir), st.ssl_build_id, hex64);
    }
}

void detect_system_info(SystemStatus& st) {
    SetSysFirmwareVersion fw{};
    if (R_SUCCEEDED(setsysGetFirmwareVersion(&fw))) {
        st.fw_major = fw.major;
        st.fw_minor = fw.minor;
        st.fw_micro = fw.micro;
        char buf[64];
        snprintf(buf, sizeof(buf), "%u.%u.%u (%s)", fw.major, fw.minor, fw.micro, fw.display_version);
        st.firmware_str = buf;
    }

    SetSysSerialNumber sn{};
    if (R_SUCCEEDED(setsysGetSerialNumber(&sn))) {
        std::string s(sn.number);
        bool blank = s.empty() || s.find("0000000000") != std::string::npos;
        st.prodinfo_is_blank_in_ram = blank;
        log_info("PRODINFO en RAM: %s (prefijo=%.4s...)",
                 blank ? "BLANKED/OCULTO (0000...)" : "REAL/ACTIVO (listo para vincular)",
                 s.empty() ? "NONE" : s.c_str());
    }

    std::string ssl40, ssl64;
    if (detect_running_ssl_build_id(ssl40, ssl64)) {
        st.ssl_build_id = ssl40;
    }

    u64 val = 0;
    if (R_SUCCEEDED(splGetConfig(kSplExosphereApiVersion, &val))) {
        st.spl_ok = true;
        u8 major = static_cast<u8>((val >> 56) & 0xFF);
        u8 minor = static_cast<u8>((val >> 48) & 0xFF);
        u8 micro = static_cast<u8>((val >> 40) & 0xFF);
        char buf[32];
        snprintf(buf, sizeof(buf), "AMS %u.%u.%u", major, minor, micro);
        st.ams_version_str = buf;
    }

    u64 emu = 0;
    if (R_SUCCEEDED(splGetConfig(kSplExosphereEmummcType, &emu))) {
        st.is_emummc = (emu != 0);
    }

    log_info("Sistema detectado: FW=%s | %s | emuMMC=%s",
             st.firmware_str.c_str(), st.ams_version_str.c_str(),
             st.is_emummc ? "SI" : "NO");
}

bool show_ip_keyboard(const std::string& initial, std::string& out_ip) {
    SwkbdConfig kbd{};
    Result rc = swkbdCreate(&kbd, 0);
    if (R_FAILED(rc)) {
        log_error("swkbdCreate fallo: 0x%x", rc);
        return false;
    }
    swkbdConfigMakePresetDefault(&kbd);
    swkbdConfigSetHeaderText(&kbd, "IP del servidor OvertureNX (IPv4)");
    swkbdConfigSetSubText(&kbd, "Ejemplo: 192.168.1.18");
    swkbdConfigSetInitialText(&kbd, initial.c_str());
    swkbdConfigSetStringLenMax(&kbd, 15);
    swkbdConfigSetType(&kbd, SwkbdType_Normal);

    char outbuf[64] = {};
    rc = swkbdShow(&kbd, outbuf, sizeof(outbuf));
    swkbdClose(&kbd);
    if (R_FAILED(rc)) {
        log_info("Teclado cancelado por el usuario (0x%x).", rc);
        return false;
    }
    out_ip = outbuf;
    return true;
}

using StepCallback = std::function<void(const std::string& step_msg, float progress)>;

OpResult do_activate(const Config& cfg, SystemStatus& st, bool do_reboot, const StepCallback& on_step = nullptr) {
    log_info(">>> Accion: ACTIVAR MODO SERVIDOR PRIVADO (reboot=%d) <<<", do_reboot ? 1 : 0);
    auto report = [&](const std::string& msg, float prog) {
        if (on_step) on_step(msg, prog);
    };

    report("Resolviendo IP del servidor...", 0.12f);
    std::string resolved_ip;
    auto r_ip = resolve_server_ip(cfg, resolved_ip);
    if (!r_ip.ok) return r_ip;

    report("Escribiendo reglas dns.mitm (" + resolved_ip + ")...", 0.28f);
    auto r_hosts = write_hosts_active(st.hosts_path, cfg, resolved_ip);
    if (!r_hosts.ok) {
        log_error("Abortando activacion: fallo escritura de hosts (%s). No se modificara exosphere.ini.",
                  r_hosts.message.c_str());
        return r_hosts;
    }

    report("Instalando parches CA SSL y navegador (.ips)...", 0.48f);
    int ssl_cnt = 0, brw_cnt = 0;
    auto r_patch = install_all_patches(st.base_dir, cfg, ssl_cnt, brw_cnt);
    if (!r_patch.ok) {
        log_error("Fallo instalando parches SSL: %s", r_patch.message.c_str());
        return r_patch;
    }

    report("Verificando parches BrowserDll...", 0.68f);
    auto brw_rep = inspect_and_autopatch_browser_dll(st.base_dir, cfg);
    brw_cnt += brw_rep.nros_autopatched;

    if (cfg.manage_exosphere) {
        report("Configurando exosphere.ini (blank_prodinfo=0)...", 0.84f);
        auto r_exo = set_blank_prodinfo_value(cfg.target_nand, 0);
        if (!r_exo.ok) return r_exo;
    }

    report("Recargando dns.mitm en caliente...", 0.94f);
    if (cfg.enable_dns_mitm_debug_log) {
        set_dns_debug_log_setting(true);
    }

    reload_dns_mitm_live();
    refresh_status(cfg, st);

    if (do_reboot) {
        log_info("Reiniciando consola via spsmShutdown(true)...");
        log_close();
        svcSleepThread(500'000'000ULL);
        Result rc = spsmShutdown(true);
        if (R_FAILED(rc)) {
            log_init(st.log_path);
            log_error("spsmShutdown(true) fallo: 0x%x. Reinicia manualmente.", rc);
            return {false, "Cambios aplicados pero fallo el reinicio. Reinicia manualmente."};
        }
    }

    return {true, "Activado -> " + resolved_ip + " (" + std::to_string(ssl_cnt) + " SSL, " + std::to_string(brw_cnt) + " Brw, +" + std::to_string(brw_rep.nros_autopatched) + " auto)"};
}

OpResult do_deactivate(const Config& cfg, SystemStatus& st, bool do_reboot, const StepCallback& on_step = nullptr) {
    log_info(">>> Accion: VOLVER A MODO OFFLINE SEGURO (reboot=%d) <<<", do_reboot ? 1 : 0);
    auto report = [&](const std::string& msg, float prog) {
        if (on_step) on_step(msg, prog);
    };

    if (cfg.manage_exosphere) {
        report("Restaurando exosphere.ini (blank_prodinfo=1)...", 0.20f);
        auto r_exo = set_blank_prodinfo_value(cfg.target_nand, 1);
        if (!r_exo.ok) return r_exo;
    }

    report("Restaurando reglas dns.mitm (Modo Offline)...", 0.46f);
    auto r_hosts = write_hosts_offline(st.hosts_path, cfg);
    if (!r_hosts.ok) return r_hosts;

    report("Eliminando parches CA (.ips)...", 0.72f);
    int ssl_rm = 0, brw_rm = 0;
    remove_all_patches(ssl_rm, brw_rm);
    set_dns_debug_log_setting(false);

    report("Recargando dns.mitm en caliente...", 0.92f);
    reload_dns_mitm_live();
    refresh_status(cfg, st);

    if (do_reboot) {
        log_info("Reiniciando consola a modo OFFLINE via spsmShutdown(true)...");
        log_close();
        svcSleepThread(500'000'000ULL);
        Result rc = spsmShutdown(true);
        if (R_FAILED(rc)) {
            log_init(st.log_path);
            log_error("spsmShutdown(true) fallo: 0x%x. Reinicia manualmente.", rc);
            return {false, "Modo OFFLINE aplicado, reinicia manualmente."};
        }
    }

    return {true, "Modo OFFLINE seguro aplicado (blank_prodinfo=1, parches eliminados)."};
}

// Inline switch flow:
// 1) Shows live progress steps directly below the switch (no floating busy modal)
// 2) Once finished, plays the liquid switch transition animation between Nintendo <-> OvertureNX
// 3) Plays a 3-second countdown directly below the switch before rebooting
bool run_main_switch_transition(Gui& gui, const Config& cfg, SystemStatus& st, UIState& ui,
                                bool to_overture, Uint32& last_ticks) {
    const bool initial_visual_mode = st.active_mode;

    auto pump_frames = [&](float duration_sec, bool visual_mode,
                           std::function<void(float elapsed)> per_frame = nullptr) -> bool {
        const Uint32 start_ticks = SDL_GetTicks();
        last_ticks = start_ticks;
        while (true) {
            if (!appletMainLoop()) return false;
            const Uint32 now = SDL_GetTicks();
            float dt = static_cast<float>(now - last_ticks) / 1000.0f;
            last_ticks = now;
            const float elapsed = static_cast<float>(now - start_ticks) / 1000.0f;

            if (per_frame) {
                per_frame(elapsed);
            }
            gui.update_animation(dt, visual_mode);
            gui.render(cfg, st, ui);

            if (elapsed >= duration_sec) {
                break;
            }
            if (!gui.is_vsync_enabled()) {
                svcSleepThread(16'000'000ULL);
            }
        }
        return true;
    };

    // Phase 1: Execute configuration steps while showing live status below the switch
    ui.view = UIView::Main;
    ui.main_status_phase = MainStatusPhase::Working;
    ui.main_status_target_overture = to_overture;
    ui.main_status_sub = to_overture
        ? "Aplicando configuración de OvertureNX — no apagues la consola"
        : "Restaurando modo Nintendo — no apagues la consola";
    ui.main_status_progress = 0.05f;

    bool aborted_by_applet = false;
    StepCallback on_step = [&](const std::string& step_msg, float progress) {
        if (aborted_by_applet) return;
        ui.main_status_title = step_msg;
        ui.main_status_progress = progress;
        if (!pump_frames(0.18f, initial_visual_mode)) {
            aborted_by_applet = true;
        }
    };

    OpResult res = to_overture
        ? do_activate(cfg, st, false, on_step)
        : do_deactivate(cfg, st, false, on_step);

    if (aborted_by_applet) {
        return false;
    }

    ui.toast_msg = res.message;
    ui.toast_ok = res.ok;
    ui.has_net_res = false;

    if (!res.ok) {
        refresh_status(cfg, st);
        ui.main_status_phase = MainStatusPhase::Error;
        ui.main_status_title = "No se pudo completar el cambio";
        ui.main_status_sub = res.message;
        ui.main_status_progress = 0.0f;
        return true;
    }

    // Phase 2: Play the liquid switch animation to the newly applied option
    const bool final_visual_mode = st.active_mode;
    ui.main_status_phase = MainStatusPhase::Switching;
    ui.main_status_title = to_overture ? "Cambiando a OvertureNX..." : "Cambiando a Nintendo...";
    ui.main_status_sub = "Configuración aplicada correctamente";
    ui.main_status_progress = 1.0f;

    if (!pump_frames(1.15f, final_visual_mode, [&](float elapsed) {
            if (elapsed >= 0.65f) {
                ui.main_status_title = to_overture ? "¡OvertureNX activado!" : "¡Modo Nintendo restaurado!";
            }
        })) {
        return false;
    }

    // Phase 3: 3-second countdown directly below the switch before rebooting
    constexpr float kCountdownSec = 3.0f;
    ui.main_status_phase = MainStatusPhase::Countdown;
    ui.main_status_sub = to_overture ? "Modo OvertureNX listo" : "Modo Nintendo (Offline) listo";

    if (!pump_frames(kCountdownSec, final_visual_mode, [&](float elapsed) {
            float rem = std::max(0.0f, kCountdownSec - elapsed);
            int sec = std::max(1, static_cast<int>(std::ceil(rem)));
            ui.main_countdown_sec = sec;
            ui.main_status_title = "Reiniciando consola en " + std::to_string(sec) + "...";
            ui.main_status_progress = rem / kCountdownSec;
        })) {
        return false;
    }

    // Final rebooting frame
    ui.main_countdown_sec = 0;
    ui.main_status_title = "Reiniciando consola...";
    ui.main_status_progress = 0.0f;
    gui.update_animation(0.016f, final_visual_mode);
    gui.render(cfg, st, ui);

    log_info("Reiniciando consola (%s) tras cuenta regresiva via spsmShutdown(true)...",
             to_overture ? "OvertureNX" : "Nintendo/Offline");
    log_close();
    svcSleepThread(200'000'000ULL);

    Result rc = spsmShutdown(true);
    if (R_FAILED(rc)) {
        log_init(st.log_path);
        log_error("spsmShutdown(true) fallo: 0x%x. Reinicia manualmente.", rc);
        ui.main_status_phase = MainStatusPhase::Error;
        ui.main_status_title = "Cambios aplicados, pero falló el reinicio";
        ui.main_status_sub = "Reinicia la consola manualmente para aplicar el cambio.";
        ui.toast_msg = "Cambios aplicados pero fallo el reinicio. Reinicia manualmente.";
        ui.toast_ok = false;
    }
    return true;
}

} // namespace

int main(int argc, char* argv[]) {
    padConfigureInput(1, HidNpadStyleSet_NpadStandard);
    PadState pad;
    padInitializeDefault(&pad);
    hidInitializeTouchScreen();

    setsysInitialize();
    splInitialize();
    spsmInitialize();
    nifmInitialize(NifmServiceType_User);
    socketInitializeDefault();

    SystemStatus st;
    st.base_dir = extract_base_dir(argc > 0 ? argv[0] : nullptr);
    st.config_path = join_path(st.base_dir, "config.json");
    st.log_path = join_path(st.base_dir, "overture.log");

    log_init(st.log_path);
    log_info("argv[0] = '%s' -> base_dir = '%s'", (argc > 0 && argv[0]) ? argv[0] : "(null)", st.base_dir.c_str());

    detect_system_info(st);

    Config cfg;
    auto load_res = load_config(st.base_dir, cfg);
    refresh_status(cfg, st);
    if (!st.ssl_build_id.empty()) {
        log_info("[SSL] BuildID activo=%s -> parche .ips %s",
                 st.ssl_build_id.c_str(),
                 st.ssl_patch_matched ? "ENCONTRADO (OK)" : "NO ENCONTRADO (FALTA .ips PARA ESTE FW!)");
    }
    dump_dns_mitm_startup_log();

    Gui gui;
    if (!gui.init()) {
        log_error("Fallo critico iniciando interfaz SDL2. Saliendo.");
        log_close();
        socketExit();
        nifmExit();
        spsmExit();
        splExit();
        setsysExit();
        return 1;
    }

    gui.sync_mode_immediate(st.active_mode);

    UIState ui;
    ui.toast_msg = load_res.message;
    ui.toast_ok = load_res.ok;

    bool dirty = true;
    bool prev_touch = false;
    int last_tx = 0, last_ty = 0;
    Uint32 last_ticks = SDL_GetTicks();

    auto execute_action = [&](UIAction act) -> bool {
        switch (act) {
            case UIAction::ExitApp:
                return false;

            case UIAction::ActivateReboot: {
                bool keep_running = run_main_switch_transition(gui, cfg, st, ui, true, last_ticks);
                prev_touch = false;
                dirty = true;
                return keep_running;
            }
            case UIAction::OfflineReboot: {
                bool keep_running = run_main_switch_transition(gui, cfg, st, ui, false, last_ticks);
                prev_touch = false;
                dirty = true;
                return keep_running;
            }
            case UIAction::EditIP: {
                std::string new_ip;
                if (show_ip_keyboard(cfg.server_ip, new_ip)) {
                    if (is_valid_ipv4(new_ip)) {
                        cfg.server_ip = new_ip;
                        auto sr = save_config(st.base_dir, cfg);
                        ui.toast_msg = sr.ok ? ("IP guardada: " + new_ip + ". Ahora aplica y reinicia.") : sr.message;
                        ui.toast_ok = sr.ok;
                    } else {
                        log_warn("Usuario introdujo IP invalida: '%s'", new_ip.c_str());
                        ui.toast_msg = "IPv4 invalida: '" + new_ip + "'";
                        ui.toast_ok = false;
                    }
                }
                ui.has_net_res = false;
                dirty = true;
                break;
            }
            case UIAction::TestNetwork: {
                gui.render_busy(cfg, st, ui, "Probando conexion con " + cfg.server_ip + "...");
                ui.net_res = run_network_diagnostics(cfg);
                ui.has_net_res = true;
                ui.toast_ok = (ui.net_res.port80_ok && ui.net_res.port443_ok);
                ui.toast_msg = ui.toast_ok ? "Servidor Go accesible en :80 y :443!"
                                           : "Algun puerto fallo. Revisa IP/Firewall y overture.log.";
                refresh_status(cfg, st);
                dirty = true;
                break;
            }
            case UIAction::ToggleDnsDebugLog: {
                bool next = !st.dns_debug_log_enabled;
                auto r = set_dns_debug_log_setting(next);
                cfg.enable_dns_mitm_debug_log = next;
                save_config(st.base_dir, cfg);
                refresh_status(cfg, st);
                ui.toast_msg = r.message;
                ui.toast_ok = r.ok;
                dirty = true;
                break;
            }
            case UIAction::ReloadDnsLive: {
                gui.render_busy(cfg, st, ui, "Recargando dns.mitm en caliente...");
                auto r = reload_dns_mitm_live();
                dump_dns_mitm_startup_log();
                refresh_status(cfg, st);
                ui.toast_msg = r.message;
                ui.toast_ok = r.ok;
                dirty = true;
                break;
            }
            case UIAction::ApplyNoReboot: {
                gui.render_busy(cfg, st, ui, "Aplicando configuracion sin reiniciar...");
                auto r = do_activate(cfg, st, false);
                ui.toast_msg = r.message;
                ui.toast_ok = r.ok;
                ui.view = UIView::Settings;
                ui.has_net_res = false;
                dirty = true;
                break;
            }
            case UIAction::OpenSettings:
            case UIAction::CloseSettings:
            case UIAction::OpenAdvanced:
            case UIAction::CloseModal:
                if (ui.main_status_phase == MainStatusPhase::Error) {
                    ui.main_status_phase = MainStatusPhase::Idle;
                }
                dirty = true;
                break;
            default:
                break;
        }
        return true;
    };

    while (appletMainLoop()) {
        Uint32 now_ticks = SDL_GetTicks();
        float dt = static_cast<float>(now_ticks - last_ticks) / 1000.0f;
        last_ticks = now_ticks;

        const bool animate_view =
            (ui.view == UIView::Main || ui.view == UIView::ConfirmActivate || ui.view == UIView::ConfirmOffline);
        if (animate_view) {
            gui.update_animation(dt, st.active_mode);
            dirty = true;
        }

        bool rendered = false;
        if (dirty) {
            gui.render(cfg, st, ui);
            dirty = false;
            rendered = true;
        }

        padUpdate(&pad);
        u64 kDown = padGetButtonsDown(&pad);

        // Touchscreen tap detection (trigger on release for crisp mobile-like UX)
        HidTouchScreenState touch{};
        bool now_touch = (hidGetTouchScreenStates(&touch, 1) > 0 && touch.count > 0);
        if (now_touch) {
            last_tx = static_cast<int>(touch.touches[0].x);
            last_ty = static_cast<int>(touch.touches[0].y);
        } else if (prev_touch) {
            UIAction tact = gui.handle_touch_tap(last_tx, last_ty, st, ui);
            dirty = true;
            if (!execute_action(tact)) break;
        }
        prev_touch = now_touch;

        if (kDown & HidNpadButton_Plus) {
            break;
        }

        if (ui.view == UIView::Main) {
            if (kDown && ui.main_status_phase == MainStatusPhase::Error) {
                ui.main_status_phase = MainStatusPhase::Idle;
                dirty = true;
            }
            if (kDown & (HidNpadButton_Left | HidNpadButton_StickLLeft)) {
                ui.main_focus = 0;
                if (st.active_mode) {
                    ui.view = UIView::ConfirmOffline;
                    ui.confirm_sel = 1;
                } else {
                    gui.trigger_slosh();
                }
                dirty = true;
            } else if (kDown & (HidNpadButton_Right | HidNpadButton_StickLRight)) {
                ui.main_focus = 0;
                if (!st.active_mode) {
                    ui.view = UIView::ConfirmActivate;
                    ui.confirm_sel = 1;
                } else {
                    gui.trigger_slosh();
                }
                dirty = true;
            } else if (kDown & (HidNpadButton_Up | HidNpadButton_StickLUp)) {
                ui.main_focus = 1;
                dirty = true;
            } else if (kDown & (HidNpadButton_Down | HidNpadButton_StickLDown)) {
                ui.main_focus = 0;
                dirty = true;
            } else if (kDown & (HidNpadButton_Minus | HidNpadButton_R | HidNpadButton_ZR)) {
                ui.main_focus = 0;
                ui.view = UIView::Settings;
                dirty = true;
            } else if (kDown & HidNpadButton_X) {
                ui.main_focus = 0;
                ui.view = UIView::Settings;
                ui.settings_sel = 0;
                if (!execute_action(UIAction::EditIP)) break;
            } else if (kDown & HidNpadButton_Y) {
                ui.main_focus = 0;
                ui.view = UIView::Settings;
                ui.settings_sel = 1;
                if (!execute_action(UIAction::TestNetwork)) break;
            } else if (kDown & HidNpadButton_A) {
                if (ui.main_focus == 1) {
                    ui.main_focus = 0;
                    ui.view = UIView::Settings;
                } else {
                    ui.view = st.active_mode ? UIView::ConfirmOffline : UIView::ConfirmActivate;
                    ui.confirm_sel = 1;
                }
                dirty = true;
            }
        } else if (ui.view == UIView::ConfirmActivate || ui.view == UIView::ConfirmOffline) {
            if (kDown & (HidNpadButton_Left | HidNpadButton_Right | HidNpadButton_StickLLeft | HidNpadButton_StickLRight)) {
                ui.confirm_sel = 1 - ui.confirm_sel;
                dirty = true;
            } else if (kDown & HidNpadButton_B) {
                ui.view = UIView::Main;
                dirty = true;
            } else if (kDown & HidNpadButton_A) {
                bool is_act = (ui.view == UIView::ConfirmActivate);
                ui.view = UIView::Main;
                if (ui.confirm_sel == 1) {
                    if (!execute_action(is_act ? UIAction::ActivateReboot : UIAction::OfflineReboot)) break;
                } else {
                    dirty = true;
                }
            }
        } else if (ui.view == UIView::Settings) {
            if (kDown & (HidNpadButton_Up | HidNpadButton_StickLUp)) {
                ui.settings_sel = (ui.settings_sel + 2) % 3;
                dirty = true;
            } else if (kDown & (HidNpadButton_Down | HidNpadButton_StickLDown)) {
                ui.settings_sel = (ui.settings_sel + 1) % 3;
                dirty = true;
            } else if (kDown & (HidNpadButton_B | HidNpadButton_Minus)) {
                ui.view = UIView::Main;
                dirty = true;
            } else if (kDown & HidNpadButton_X) {
                ui.settings_sel = 0;
                if (!execute_action(UIAction::EditIP)) break;
            } else if (kDown & HidNpadButton_Y) {
                ui.settings_sel = 1;
                if (!execute_action(UIAction::TestNetwork)) break;
            } else if (kDown & HidNpadButton_A) {
                switch (ui.settings_sel) {
                    case 0: if (!execute_action(UIAction::EditIP)) goto done; break;
                    case 1: if (!execute_action(UIAction::TestNetwork)) goto done; break;
                    case 2: ui.view = UIView::Advanced; ui.adv_sel = 0; dirty = true; break;
                }
            }
        } else if (ui.view == UIView::Advanced) {
            if (kDown & (HidNpadButton_Up | HidNpadButton_StickLUp)) {
                ui.adv_sel = (ui.adv_sel + 3) % 4;
                dirty = true;
            } else if (kDown & (HidNpadButton_Down | HidNpadButton_StickLDown)) {
                ui.adv_sel = (ui.adv_sel + 1) % 4;
                dirty = true;
            } else if (kDown & HidNpadButton_B) {
                ui.view = UIView::Settings;
                dirty = true;
            } else if (kDown & HidNpadButton_A) {
                switch (ui.adv_sel) {
                    case 0: execute_action(UIAction::ToggleDnsDebugLog); break;
                    case 1: execute_action(UIAction::ReloadDnsLive); break;
                    case 2: execute_action(UIAction::ApplyNoReboot); break;
                    case 3: ui.view = UIView::Settings; dirty = true; break;
                }
            }
        }

        if (!rendered || !gui.is_vsync_enabled()) {
            svcSleepThread(16'000'000ULL);
        }
    }

done:
    gui.shutdown();
    log_close();
    socketExit();
    nifmExit();
    spsmExit();
    splExit();
    setsysExit();
    return 0;
}
