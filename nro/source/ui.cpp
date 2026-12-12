#include "ui.hpp"

#include <switch.h>
#include <algorithm>
#include <cmath>
#include <cstdio>

namespace overture {

namespace {

constexpr int SCREEN_W = 1280;
constexpr int SCREEN_H = 720;

// Palette matching OvertureNX cover art (Midnight Navy + Switch Red + Neon Cyan)
constexpr SDL_Color COL_BG          = {11, 16, 32, 255};
constexpr SDL_Color COL_HEADER      = {16, 23, 44, 255};
constexpr SDL_Color COL_FOOTER      = {14, 20, 38, 255};
constexpr SDL_Color COL_CARD        = {21, 30, 54, 255};
constexpr SDL_Color COL_CARD_SEL    = {30, 44, 78, 255};
constexpr SDL_Color COL_BORDER      = {40, 56, 94, 255};
constexpr SDL_Color COL_RED         = {230, 0, 18, 255};
constexpr SDL_Color COL_RED_SOFT    = {72, 18, 28, 255};
constexpr SDL_Color COL_CYAN        = {0, 216, 255, 255};
constexpr SDL_Color COL_CYAN_SOFT   = {14, 54, 74, 255};
constexpr SDL_Color COL_GREEN       = {34, 197, 94, 255};
constexpr SDL_Color COL_GREEN_SOFT  = {18, 62, 42, 255};
constexpr SDL_Color COL_AMBER       = {245, 158, 11, 255};
constexpr SDL_Color COL_AMBER_SOFT  = {68, 48, 16, 255};
constexpr SDL_Color COL_TEXT        = {244, 247, 255, 255};
constexpr SDL_Color COL_MUTED       = {148, 163, 196, 255};
constexpr SDL_Color COL_DIM         = {105, 120, 154, 255};
constexpr SDL_Color COL_MODAL_BG    = {18, 26, 48, 255};

std::string truncate_str(const std::string& s, size_t max_chars) {
    if (s.size() <= max_chars) return s;
    if (max_chars < 4) return s.substr(0, max_chars);
    return s.substr(0, max_chars - 3) + "...";
}

} // namespace

Gui::~Gui() {
    shutdown();
}

bool Gui::init() {
    compute_layout();

    if (R_SUCCEEDED(plInitialize(PlServiceType_User))) {
        pl_inited_ = true;
    } else {
        log_error("UI: plInitialize(PlServiceType_User) fallo");
        return false;
    }

    if (SDL_Init(SDL_INIT_VIDEO) != 0) {
        log_error("UI: SDL_Init(VIDEO) fallo: %s", SDL_GetError());
        return false;
    }
    sdl_inited_ = true;

    if (TTF_Init() != 0) {
        log_error("UI: TTF_Init fallo: %s", TTF_GetError());
        return false;
    }
    ttf_inited_ = true;

    win_ = SDL_CreateWindow("OvertureNX", SDL_WINDOWPOS_CENTERED, SDL_WINDOWPOS_CENTERED,
                            SCREEN_W, SCREEN_H, SDL_WINDOW_FULLSCREEN);
    if (!win_) {
        log_error("UI: SDL_CreateWindow fallo: %s", SDL_GetError());
        return false;
    }

    ren_ = SDL_CreateRenderer(win_, -1, SDL_RENDERER_ACCELERATED | SDL_RENDERER_PRESENTVSYNC);
    if (!ren_) {
        log_warn("UI: aceleracion fallo (%s), usando software renderer", SDL_GetError());
        ren_ = SDL_CreateRenderer(win_, -1, SDL_RENDERER_SOFTWARE);
    }
    if (!ren_) {
        log_error("UI: SDL_CreateRenderer fallo: %s", SDL_GetError());
        return false;
    }
    SDL_SetRenderDrawBlendMode(ren_, SDL_BLENDMODE_BLEND);

    PlFontData font_data{};
    if (R_FAILED(plGetSharedFontByType(&font_data, PlSharedFontType_Standard))) {
        log_error("UI: plGetSharedFontByType fallo");
        return false;
    }

    auto open_shared = [&](int pt) -> TTF_Font* {
        SDL_RWops* rw = SDL_RWFromConstMem(font_data.address, static_cast<int>(font_data.size));
        if (!rw) return nullptr;
        return TTF_OpenFontRW(rw, 1, pt);
    };

    font_xl_ = open_shared(28);
    font_lg_ = open_shared(21);
    font_md_ = open_shared(17);
    font_sm_ = open_shared(14);
    if (!font_xl_ || !font_lg_ || !font_md_ || !font_sm_) {
        log_error("UI: TTF_OpenFontRW fallo: %s", TTF_GetError());
        return false;
    }

    log_info("UI: Interfaz grafica SDL2 1280x720 iniciada correctamente.");
    return true;
}

void Gui::shutdown() {
    if (font_xl_) { TTF_CloseFont(font_xl_); font_xl_ = nullptr; }
    if (font_lg_) { TTF_CloseFont(font_lg_); font_lg_ = nullptr; }
    if (font_md_) { TTF_CloseFont(font_md_); font_md_ = nullptr; }
    if (font_sm_) { TTF_CloseFont(font_sm_); font_sm_ = nullptr; }
    if (ren_) { SDL_DestroyRenderer(ren_); ren_ = nullptr; }
    if (win_) { SDL_DestroyWindow(win_); win_ = nullptr; }
    if (ttf_inited_) { TTF_Quit(); ttf_inited_ = false; }
    if (sdl_inited_) { SDL_Quit(); sdl_inited_ = false; }
    if (pl_inited_) { plExit(); pl_inited_ = false; }
}

void Gui::compute_layout() {
    // 5 spacious action cards on the left column
    int y = 122;
    for (int i = 0; i < 5; ++i) {
        main_cards_[i] = {42, y, 718, 92};
        y += 104;
    }

    // Confirm modal buttons
    confirm_btns_[0] = {370, 420, 250, 62};
    confirm_btns_[1] = {660, 420, 250, 62};

    // Advanced modal 4 action rows
    int ay = 164;
    for (int i = 0; i < 4; ++i) {
        adv_cards_[i] = {210, ay, 860, 66};
        ay += 76;
    }

    // Top-right exit touch shortcut in footer
    exit_btn_ = {1120, 668, 128, 40};
}

void Gui::fill_circle(int cx, int cy, int r, SDL_Color col) {
    SDL_SetRenderDrawColor(ren_, col.r, col.g, col.b, col.a);
    for (int dy = -r; dy <= r; ++dy) {
        int dx = static_cast<int>(std::sqrt(static_cast<double>(r * r - dy * dy)));
        SDL_RenderDrawLine(ren_, cx - dx, cy + dy, cx + dx, cy + dy);
    }
}

void Gui::draw_rounded_rect(int x, int y, int w, int h, int r, SDL_Color fill, SDL_Color border, int border_w) {
    if (r > h / 2) r = h / 2;
    if (r > w / 2) r = w / 2;

    auto fill_rr = [&](int rx, int ry, int rw, int rh, int rad, SDL_Color c) {
        SDL_SetRenderDrawColor(ren_, c.r, c.g, c.b, c.a);
        SDL_Rect mid{rx + rad, ry, rw - 2 * rad, rh};
        SDL_RenderFillRect(ren_, &mid);
        SDL_Rect left{rx, ry + rad, rad, rh - 2 * rad};
        SDL_RenderFillRect(ren_, &left);
        SDL_Rect right{rx + rw - rad, ry + rad, rad, rh - 2 * rad};
        SDL_RenderFillRect(ren_, &right);

        for (int dy = 0; dy < rad; ++dy) {
            int dx = static_cast<int>(std::sqrt(static_cast<double>(rad * rad - (rad - dy) * (rad - dy))));
            int x1 = rx + rad - dx;
            int x2 = rx + rw - rad + dx - 1;
            SDL_RenderDrawLine(ren_, x1, ry + dy, x2, ry + dy);
            SDL_RenderDrawLine(ren_, x1, ry + rh - 1 - dy, x2, ry + rh - 1 - dy);
        }
    };

    if (border_w > 0 && border.a > 0) {
        fill_rr(x, y, w, h, r, border);
        fill_rr(x + border_w, y + border_w, w - 2 * border_w, h - 2 * border_w,
                std::max(1, r - border_w), fill);
    } else {
        fill_rr(x, y, w, h, r, fill);
    }
}

int Gui::measure_text_w(TTF_Font* font, const std::string& text) {
    if (!font || text.empty()) return 0;
    int w = 0, h = 0;
    TTF_SizeUTF8(font, text.c_str(), &w, &h);
    return w;
}

void Gui::draw_text(TTF_Font* font, const std::string& text, int x, int y, SDL_Color col, int max_w) {
    if (!font || text.empty()) return;
    SDL_Surface* surf = nullptr;
    if (max_w > 0) {
        surf = TTF_RenderUTF8_Blended_Wrapped(font, text.c_str(), col, static_cast<Uint32>(max_w));
    } else {
        surf = TTF_RenderUTF8_Blended(font, text.c_str(), col);
    }
    if (!surf) return;
    SDL_Texture* tex = SDL_CreateTextureFromSurface(ren_, surf);
    if (tex) {
        SDL_Rect dst{x, y, surf->w, surf->h};
        SDL_RenderCopy(ren_, tex, nullptr, &dst);
        SDL_DestroyTexture(tex);
    }
    SDL_FreeSurface(surf);
}

void Gui::draw_pill(int x, int y, const std::string& text, SDL_Color bg, SDL_Color border, SDL_Color fg, int& out_w) {
    int tw = measure_text_w(font_sm_, text);
    int pw = tw + 24;
    int ph = 30;
    draw_rounded_rect(x, y, pw, ph, 15, bg, border, 1);
    draw_text(font_sm_, text, x + 12, y + 6, fg);
    out_w = pw;
}

void Gui::draw_emblem(int cx, int cy) {
    // Stylized red & cyan OvertureNX emblem
    fill_circle(cx - 4, cy, 20, COL_RED);
    fill_circle(cx + 4, cy, 20, COL_CYAN);
    fill_circle(cx, cy, 13, COL_HEADER);
    SDL_SetRenderDrawColor(ren_, COL_RED.r, COL_RED.g, COL_RED.b, 255);
    SDL_Rect ljoy{cx - 7, cy - 8, 5, 16};
    SDL_RenderFillRect(ren_, &ljoy);
    SDL_SetRenderDrawColor(ren_, COL_CYAN.r, COL_CYAN.g, COL_CYAN.b, 255);
    SDL_Rect rjoy{cx + 2, cy - 8, 5, 16};
    SDL_RenderFillRect(ren_, &rjoy);
}

void Gui::draw_header(const Config& cfg, const SystemStatus& st) {
    SDL_SetRenderDrawColor(ren_, COL_HEADER.r, COL_HEADER.g, COL_HEADER.b, 255);
    SDL_Rect hdr{0, 0, SCREEN_W, 88};
    SDL_RenderFillRect(ren_, &hdr);

    SDL_SetRenderDrawColor(ren_, COL_BORDER.r, COL_BORDER.g, COL_BORDER.b, 255);
    SDL_RenderDrawLine(ren_, 0, 88, SCREEN_W, 88);

    draw_emblem(66, 44);
    draw_text(font_xl_, "OvertureNX", 104, 18, COL_TEXT);

    char sub[128];
    snprintf(sub, sizeof(sub), "v%s  |  FW %u.%u.%u  |  %s  |  %s",
             APP_VERSION, st.fw_major, st.fw_minor, st.fw_micro,
             st.ams_version_str.c_str(), st.is_emummc ? "emuMMC" : "sysMMC");
    draw_text(font_sm_, sub, 106, 54, COL_MUTED);

    // Big Status Pill on top right
    std::string status_txt = st.active_mode
        ? ("RED PRIVADA ACTIVA  (" + (st.active_server_ip.empty() ? cfg.server_ip : st.active_server_ip) + ")")
        : "MODO OFFLINE SEGURO (Nintendo bloqueado)";
    SDL_Color bg = st.active_mode ? COL_GREEN_SOFT : COL_AMBER_SOFT;
    SDL_Color bd = st.active_mode ? COL_GREEN : COL_AMBER;
    SDL_Color fg = st.active_mode ? COL_GREEN : COL_AMBER;

    int tw = measure_text_w(font_md_, status_txt);
    int pw = tw + 46;
    int px = SCREEN_W - 40 - pw;
    draw_rounded_rect(px, 22, pw, 44, 22, bg, bd, 2);
    fill_circle(px + 20, 44, 6, fg);
    draw_text(font_md_, status_txt, px + 34, 32, fg);
}

void Gui::draw_main_actions(const Config& cfg, const SystemStatus& st, const UIState& ui) {
    draw_text(font_sm_, "ACCIONES PRINCIPALES  (toca una tarjeta o usa Joy-Con + A)", 46, 98, COL_DIM);

    struct CardDef {
        std::string title;
        std::string subtitle;
        std::string badge;
        SDL_Color accent;
        SDL_Color badge_bg;
    };

    CardDef items[5] = {
        {
            st.active_mode ? "Actualizar Red Privada y Reiniciar" : "Activar Red Privada y Reiniciar",
            "Aplica DNS, parches SSL/Browser, desbloquea PRODINFO y reinicia la Switch",
            st.active_mode ? "ACTIVO" : "RECOMENDADO",
            st.active_mode ? COL_GREEN : COL_RED,
            st.active_mode ? COL_GREEN_SOFT : COL_RED_SOFT
        },
        {
            "Volver a Modo Offline Seguro y Reiniciar",
            "Restaura blank_prodinfo=1, quita parches y deja bloqueado a Nintendo",
            "REVERSIBLE",
            COL_AMBER,
            COL_AMBER_SOFT
        },
        {
            "Cambiar IP del Servidor",
            "Edita server_ip con teclado en pantalla y guarda config.json",
            cfg.server_ddns.empty() ? cfg.server_ip : cfg.server_ddns,
            COL_CYAN,
            COL_CYAN_SOFT
        },
        {
            "Probar Conexion con el Servidor",
            "Comprueba puertos :80 y :443 en tu PC y resolucion DNS actual",
            "DIAGNOSTICO",
            COL_CYAN,
            COL_CYAN_SOFT
        },
        {
            "Opciones Avanzadas y Logs",
            "Recargar dns.mitm sin reiniciar, aplicar sin reinicio y ver overture.log",
            "HERRAMIENTAS",
            COL_MUTED,
            COL_CARD
        }
    };

    for (int i = 0; i < 5; ++i) {
        const auto& r = main_cards_[i];
        bool sel = (ui.view == UIView::Main && ui.main_sel == i);
        SDL_Color fill = sel ? COL_CARD_SEL : COL_CARD;
        SDL_Color border = sel ? items[i].accent : COL_BORDER;
        int bw = sel ? 3 : 1;

        draw_rounded_rect(r.x, r.y, r.w, r.h, 14, fill, border, bw);

        // Left colored accent bar
        draw_rounded_rect(r.x + 12, r.y + 18, 6, r.h - 36, 3, items[i].accent, items[i].accent, 0);

        draw_text(font_lg_, items[i].title, r.x + 32, r.y + 16, COL_TEXT);
        draw_text(font_sm_, items[i].subtitle, r.x + 32, r.y + 52, COL_MUTED);

        // Right-aligned pill badge
        int tw = measure_text_w(font_sm_, items[i].badge);
        int pw = tw + 22;
        int bx = r.x + r.w - pw - 18;
        int dummy = 0;
        draw_pill(bx, r.y + 18, items[i].badge, items[i].badge_bg, items[i].accent, items[i].accent, dummy);
    }
}

void Gui::draw_status_panel(const Config& cfg, const SystemStatus& st, const UIState& ui) {
    const int px = 788;
    const int pw = 450;

    draw_text(font_sm_, "ESTADO DEL SISTEMA", px + 4, 98, COL_DIM);

    // Top system card
    draw_rounded_rect(px, 122, pw, 306, 14, COL_CARD, COL_BORDER, 1);

    auto draw_row = [&](int y, const std::string& label, const std::string& val, SDL_Color val_col) {
        draw_text(font_sm_, label, px + 20, y, COL_MUTED);
        int vw = measure_text_w(font_md_, val);
        draw_text(font_md_, val, px + pw - 20 - vw, y - 2, val_col);
        SDL_SetRenderDrawColor(ren_, 30, 42, 72, 255);
        SDL_RenderDrawLine(ren_, px + 20, y + 30, px + pw - 20, y + 30);
    };

    draw_row(142, "Servidor configurado", truncate_str(cfg.server_ip, 22), COL_CYAN);
    draw_row(182, "IP de esta Switch", st.switch_ip, st.switch_ip == "Sin red" ? COL_AMBER : COL_TEXT);

    std::string exo_val = (st.blank_prodinfo_emummc == 0) ? "0 (Listo)" :
                          (st.blank_prodinfo_emummc == 1) ? "1 (Oculto)" : "No definido";
    draw_row(222, "/exosphere.ini", exo_val, st.blank_prodinfo_emummc == 0 ? COL_GREEN : COL_AMBER);

    draw_row(262, "PRODINFO en RAM",
             st.prodinfo_is_blank_in_ram ? "OCULTO (reinicia)" : "ACTIVO (listo)",
             st.prodinfo_is_blank_in_ram ? COL_AMBER : COL_GREEN);

    char patch_txt[64];
    snprintf(patch_txt, sizeof(patch_txt), "%d/%d SSL  |  %d/%d Web",
             st.ssl_patches_installed, st.ssl_patches_available,
             st.browser_patches_installed, st.browser_patches_available);
    draw_row(302, "Parches CA (.ips)", patch_txt,
             (st.ssl_patches_installed > 0) ? COL_GREEN : COL_MUTED);

    std::string bid_txt = st.ssl_build_id.empty()
        ? "No detectado"
        : (st.ssl_build_id.substr(0, 10) + (st.ssl_patch_matched ? " [MATCH]" : " [SIN IPS]"));
    draw_row(342, "SSL Build ID", bid_txt,
             st.ssl_build_id.empty() ? COL_MUTED : (st.ssl_patch_matched ? COL_GREEN : COL_RED));

    char dom_txt[64];
    snprintf(dom_txt, sizeof(dom_txt), "%zu redir  |  %zu juego  |  %zu bloq",
             cfg.redirect_domains.size(), cfg.game_domains.size(), cfg.block_domains.size());
    draw_text(font_sm_, "Reglas dns.mitm", px + 20, 382, COL_MUTED);
    int dw = measure_text_w(font_sm_, dom_txt);
    draw_text(font_sm_, dom_txt, px + pw - 20 - dw, 382, COL_TEXT);

    // Bottom Result / Network Diagnostics Card
    const int dy = 446;
    const int dh = 188;
    SDL_Color res_border = ui.toast_ok ? COL_BORDER : COL_RED;
    draw_rounded_rect(px, dy, pw, dh, 14, COL_CARD, res_border, ui.toast_ok ? 1 : 2);

    if (ui.has_net_res) {
        draw_text(font_md_, "Resultado de Prueba de Red", px + 20, dy + 14, COL_CYAN);
        draw_text(font_sm_, std::string("HTTP  :80  -> ") + (ui.net_res.port80_ok ? "OK  " : "FALLO  ") + truncate_str(ui.net_res.port80_detail, 28),
                  px + 20, dy + 46, ui.net_res.port80_ok ? COL_GREEN : COL_RED);
        draw_text(font_sm_, std::string("HTTPS :443 -> ") + (ui.net_res.port443_ok ? "OK  " : "FALLO  ") + truncate_str(ui.net_res.port443_detail, 28),
                  px + 20, dy + 72, ui.net_res.port443_ok ? COL_GREEN : COL_RED);
        draw_text(font_sm_, "DNS accounts -> " + ui.net_res.dns_accounts_ip, px + 20, dy + 104, COL_TEXT);
        draw_text(font_sm_, "DNS baas     -> " + ui.net_res.dns_baas_ip, px + 20, dy + 128, COL_TEXT);
        draw_text(font_sm_, "DNS ctest    -> " + ui.net_res.dns_ctest_ip, px + 20, dy + 152, COL_TEXT);
    } else {
        draw_text(font_md_, "Ultimo Estado", px + 20, dy + 16, ui.toast_ok ? COL_GREEN : COL_RED);
        draw_text(font_md_, ui.toast_msg.empty() ? "Listo. Elige una accion a la izquierda." : ui.toast_msg,
                  px + 20, dy + 50, COL_TEXT, pw - 40);
        if (!st.conflicting_hosts_warning.empty()) {
            draw_text(font_sm_, st.conflicting_hosts_warning, px + 20, dy + 124, COL_RED, pw - 40);
        } else {
            draw_text(font_sm_, "Consejo: primero prueba [Probar Conexion] y luego activa la red.",
                      px + 20, dy + 132, COL_DIM, pw - 40);
        }
    }
}

void Gui::draw_footer(const UIState& ui) {
    SDL_SetRenderDrawColor(ren_, COL_FOOTER.r, COL_FOOTER.g, COL_FOOTER.b, 255);
    SDL_Rect ftr{0, 656, SCREEN_W, 64};
    SDL_RenderFillRect(ren_, &ftr);

    SDL_SetRenderDrawColor(ren_, COL_BORDER.r, COL_BORDER.g, COL_BORDER.b, 255);
    SDL_RenderDrawLine(ren_, 0, 656, SCREEN_W, 656);

    const char* hints = (ui.view == UIView::Main)
        ? "[Arriba/Abajo] Navegar    [A] Seleccionar    [X] Editar IP    [Y] Probar Red    [Tactil] Tocar"
        : "[Arriba/Abajo] Navegar    [A] Confirmar    [B] Volver    [Tactil] Tocar";
    draw_text(font_sm_, hints, 42, 678, COL_MUTED);

    // Touch-friendly Exit button on bottom right
    draw_rounded_rect(exit_btn_.x, exit_btn_.y, exit_btn_.w, exit_btn_.h, 10, COL_RED_SOFT, COL_RED, 1);
    draw_text(font_sm_, "[+] Salir", exit_btn_.x + 28, exit_btn_.y + 10, COL_TEXT);
}

void Gui::draw_confirm_modal(const UIState& ui, const std::string& title, const std::string& line1,
                             const std::string& line2, SDL_Color accent) {
    SDL_SetRenderDrawColor(ren_, 0, 0, 0, 175);
    SDL_Rect dim{0, 0, SCREEN_W, SCREEN_H};
    SDL_RenderFillRect(ren_, &dim);

    draw_rounded_rect(310, 188, 660, 336, 18, COL_MODAL_BG, accent, 2);
    draw_text(font_xl_, title, 348, 224, COL_TEXT);
    draw_text(font_md_, line1, 348, 282, COL_MUTED, 584);
    draw_text(font_sm_, line2, 348, 348, COL_CYAN, 584);

    // Button 0: Confirm
    bool s0 = (ui.confirm_sel == 0);
    draw_rounded_rect(confirm_btns_[0].x, confirm_btns_[0].y, confirm_btns_[0].w, confirm_btns_[0].h,
                      12, s0 ? accent : COL_CARD, accent, s0 ? 3 : 1);
    int w0 = measure_text_w(font_md_, "[A] Confirmar y Reiniciar");
    draw_text(font_md_, "[A] Confirmar y Reiniciar",
              confirm_btns_[0].x + (confirm_btns_[0].w - w0) / 2, confirm_btns_[0].y + 19, COL_TEXT);

    // Button 1: Cancel
    bool s1 = (ui.confirm_sel == 1);
    draw_rounded_rect(confirm_btns_[1].x, confirm_btns_[1].y, confirm_btns_[1].w, confirm_btns_[1].h,
                      12, s1 ? COL_CARD_SEL : COL_CARD, s1 ? COL_TEXT : COL_BORDER, s1 ? 3 : 1);
    int w1 = measure_text_w(font_md_, "[B] Cancelar");
    draw_text(font_md_, "[B] Cancelar",
              confirm_btns_[1].x + (confirm_btns_[1].w - w1) / 2, confirm_btns_[1].y + 19, COL_TEXT);
}

void Gui::draw_advanced_modal(const SystemStatus& st, const UIState& ui) {
    SDL_SetRenderDrawColor(ren_, 0, 0, 0, 185);
    SDL_Rect dim{0, 0, SCREEN_W, SCREEN_H};
    SDL_RenderFillRect(ren_, &dim);

    draw_rounded_rect(176, 80, 928, 566, 18, COL_MODAL_BG, COL_CYAN, 2);
    draw_text(font_xl_, "Opciones Avanzadas y Registro (overture.log)", 210, 108, COL_TEXT);

    std::string labels[4] = {
        std::string("Log debug de dns.mitm en system_settings.ini:  ") + (st.dns_debug_log_enabled ? "ACTIVADO (ON)" : "DESACTIVADO (OFF)"),
        "Recargar dns.mitm en caliente (IPC) y volcar startup.log",
        "Aplicar configuracion SIN reiniciar (solo pruebas avanzadas)",
        "Cerrar y volver al menu principal"
    };
    SDL_Color accents[4] = {COL_CYAN, COL_CYAN, COL_AMBER, COL_MUTED};

    for (int i = 0; i < 4; ++i) {
        bool sel = (ui.adv_sel == i);
        const auto& r = adv_cards_[i];
        draw_rounded_rect(r.x, r.y, r.w, r.h, 12, sel ? COL_CARD_SEL : COL_CARD,
                          sel ? accents[i] : COL_BORDER, sel ? 3 : 1);
        draw_text(font_md_, labels[i], r.x + 22, r.y + 21, COL_TEXT);
    }

    // Recent log viewer inside advanced modal
    draw_rounded_rect(210, 474, 860, 150, 10, COL_BG, COL_BORDER, 1);
    draw_text(font_sm_, "Ultimas lineas de sdmc:/switch/overture-nx/overture.log:", 226, 482, COL_CYAN);
    auto recent = log_recent_lines(5);
    int ly = 506;
    for (const auto& l : recent) {
        draw_text(font_sm_, truncate_str(l, 96), 226, ly, COL_MUTED);
        ly += 22;
    }
}

void Gui::draw_busy_overlay(const std::string& msg) {
    SDL_SetRenderDrawColor(ren_, 0, 0, 0, 190);
    SDL_Rect dim{0, 0, SCREEN_W, SCREEN_H};
    SDL_RenderFillRect(ren_, &dim);

    draw_rounded_rect(380, 290, 520, 130, 16, COL_MODAL_BG, COL_CYAN, 2);
    int tw = measure_text_w(font_lg_, msg);
    draw_text(font_lg_, msg, 380 + (520 - tw) / 2, 340, COL_TEXT);
}

void Gui::render(const Config& cfg, const SystemStatus& st, const UIState& ui) {
    SDL_SetRenderDrawColor(ren_, COL_BG.r, COL_BG.g, COL_BG.b, 255);
    SDL_RenderClear(ren_);

    draw_header(cfg, st);
    draw_main_actions(cfg, st, ui);
    draw_status_panel(cfg, st, ui);
    draw_footer(ui);

    if (ui.view == UIView::ConfirmActivate) {
        draw_confirm_modal(ui,
            "Activar Red Privada y Reiniciar?",
            "Se aplicara dns.mitm (-> " + cfg.server_ip + "), se instalaran los parches SSL/Browser y se pondra blank_prodinfo_emummc=0 en /exosphere.ini.",
            "La consola se reiniciara automaticamente para cargar los cambios.",
            COL_RED);
    } else if (ui.view == UIView::ConfirmOffline) {
        draw_confirm_modal(ui,
            "Volver a Modo Offline Seguro?",
            "Se restaurara blank_prodinfo_emummc=1 en /exosphere.ini, se eliminaran los parches SSL/Browser y se bloqueara todo trafico a Nintendo.",
            "La consola se reiniciara automaticamente en modo seguro.",
            COL_AMBER);
    } else if (ui.view == UIView::Advanced) {
        draw_advanced_modal(st, ui);
    }

    SDL_RenderPresent(ren_);
}

void Gui::render_busy(const Config& cfg, const SystemStatus& st, const UIState& ui, const std::string& busy_msg) {
    SDL_SetRenderDrawColor(ren_, COL_BG.r, COL_BG.g, COL_BG.b, 255);
    SDL_RenderClear(ren_);

    draw_header(cfg, st);
    draw_main_actions(cfg, st, ui);
    draw_status_panel(cfg, st, ui);
    draw_footer(ui);
    draw_busy_overlay(busy_msg);

    SDL_RenderPresent(ren_);
}

UIAction Gui::handle_touch_tap(int tx, int ty, UIState& ui) {
    if (exit_btn_.contains(tx, ty) && ui.view == UIView::Main) {
        return UIAction::ExitApp;
    }

    if (ui.view == UIView::Main) {
        for (int i = 0; i < 5; ++i) {
            if (main_cards_[i].contains(tx, ty)) {
                ui.main_sel = i;
                switch (i) {
                    case 0: ui.view = UIView::ConfirmActivate; ui.confirm_sel = 0; return UIAction::None;
                    case 1: ui.view = UIView::ConfirmOffline;  ui.confirm_sel = 0; return UIAction::None;
                    case 2: return UIAction::EditIP;
                    case 3: return UIAction::TestNetwork;
                    case 4: ui.view = UIView::Advanced; ui.adv_sel = 0; return UIAction::None;
                }
            }
        }
        return UIAction::None;
    }

    if (ui.view == UIView::ConfirmActivate || ui.view == UIView::ConfirmOffline) {
        if (confirm_btns_[0].contains(tx, ty)) {
            ui.confirm_sel = 0;
            bool act = (ui.view == UIView::ConfirmActivate);
            ui.view = UIView::Main;
            return act ? UIAction::ActivateReboot : UIAction::OfflineReboot;
        }
        if (confirm_btns_[1].contains(tx, ty)) {
            ui.view = UIView::Main;
            return UIAction::CloseModal;
        }
        return UIAction::None;
    }

    if (ui.view == UIView::Advanced) {
        for (int i = 0; i < 4; ++i) {
            if (adv_cards_[i].contains(tx, ty)) {
                ui.adv_sel = i;
                switch (i) {
                    case 0: return UIAction::ToggleDnsDebugLog;
                    case 1: return UIAction::ReloadDnsLive;
                    case 2: return UIAction::ApplyNoReboot;
                    case 3: ui.view = UIView::Main; return UIAction::CloseModal;
                }
            }
        }
    }
    return UIAction::None;
}

} // namespace overture
