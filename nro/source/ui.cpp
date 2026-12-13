#include "ui.hpp"

#include <switch.h>
#include <algorithm>
#include <cmath>
#include <cstdio>

namespace overture {

namespace {

constexpr int SCREEN_W = 1280;
constexpr int SCREEN_H = 720;

constexpr int SW_W = 240;
constexpr int SW_H = 114;

constexpr float PI_F = 3.14159265f;

// Palette faithfully adapted from overture_nx.html
constexpr SDL_Color COL_MAIN_BG      = {11, 16, 27, 255};   // #0b101b
constexpr SDL_Color COL_SETTINGS_BG  = {13, 19, 33, 255};   // #0d1321
constexpr SDL_Color COL_HEADER       = {11, 16, 29, 255};   // #0b101d
constexpr SDL_Color COL_FOOTER       = {11, 16, 29, 255};   // #0b101d
constexpr SDL_Color COL_CARD         = {20, 29, 49, 255};   // #141d31
constexpr SDL_Color COL_CARD_SEL     = {24, 36, 61, 255};   // #18243d
constexpr SDL_Color COL_SYS_CARD     = {19, 28, 46, 255};   // #131c2e
constexpr SDL_Color COL_MODAL_BG     = {18, 26, 45, 255};   // #121a2d
constexpr SDL_Color COL_BORDER       = {42, 56, 84, 255};
constexpr SDL_Color COL_DIVIDER      = {30, 41, 59, 255};
constexpr SDL_Color COL_BTN_SLATE    = {30, 41, 59, 255};
constexpr SDL_Color COL_BTN_SLATE_HL = {51, 65, 85, 255};

constexpr SDL_Color COL_NINTENDO     = {230, 0, 18, 255};   // #e60012
constexpr SDL_Color COL_NINTENDO_LT  = {255, 69, 84, 255};  // #ff4554
constexpr SDL_Color COL_RED_SOFT     = {66, 16, 28, 255};
constexpr SDL_Color COL_ROSE_BTN     = {225, 29, 72, 255};  // #e11d48

constexpr SDL_Color COL_OVERTURE     = {0, 195, 227, 255};  // #00c3e3
constexpr SDL_Color COL_OVERTURE_LT  = {56, 232, 255, 255}; // #38e8ff
constexpr SDL_Color COL_CYAN_SOFT    = {12, 52, 70, 255};

constexpr SDL_Color COL_GREEN        = {34, 197, 94, 255};  // #22c55e
constexpr SDL_Color COL_GREEN_SOFT   = {18, 62, 42, 255};
constexpr SDL_Color COL_AMBER        = {245, 158, 11, 255}; // #f59e0b
constexpr SDL_Color COL_AMBER_SOFT   = {64, 44, 14, 255};

constexpr SDL_Color COL_TEXT         = {241, 245, 249, 255}; // #f1f5f9
constexpr SDL_Color COL_TEXT_DARK    = {9, 14, 26, 255};     // #090e1a
constexpr SDL_Color COL_MUTED        = {148, 163, 184, 255}; // #94a3b8
constexpr SDL_Color COL_DIM          = {100, 116, 139, 255}; // #64748b

inline float clampf(float v, float lo, float hi) {
    return v < lo ? lo : (v > hi ? hi : v);
}

inline float lerpf(float a, float b, float t) {
    return a + (b - a) * t;
}

inline uint8_t to_u8(float v) {
    int i = static_cast<int>(v + 0.5f);
    if (i < 0) return 0;
    if (i > 255) return 255;
    return static_cast<uint8_t>(i);
}

inline uint32_t pack_argb(uint8_t a, uint8_t r, uint8_t g, uint8_t b) {
    return (static_cast<uint32_t>(a) << 24) |
           (static_cast<uint32_t>(r) << 16) |
           (static_cast<uint32_t>(g) << 8)  |
           static_cast<uint32_t>(b);
}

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
    if (ren_) {
        vsync_enabled_ = true;
    } else {
        log_warn("UI: aceleracion fallo (%s), usando software renderer", SDL_GetError());
        ren_ = SDL_CreateRenderer(win_, -1, SDL_RENDERER_SOFTWARE);
        vsync_enabled_ = false;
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

    font_xxl_ = open_shared(46);
    font_xl_  = open_shared(26);
    font_lg_  = open_shared(21);
    font_md_  = open_shared(17);
    font_sm_  = open_shared(14);
    if (!font_xxl_ || !font_xl_ || !font_lg_ || !font_md_ || !font_sm_) {
        log_error("UI: TTF_OpenFontRW fallo: %s", TTF_GetError());
        return false;
    }

    init_cached_textures();
    compute_layout();

    log_info("UI: Interfaz grafica SDL2 1280x720 (Liquid Switch + Ajustes) iniciada.");
    return true;
}

void Gui::destroy_cached_tex(CachedTex& ct) {
    if (ct.tex) {
        SDL_DestroyTexture(ct.tex);
        ct.tex = nullptr;
    }
    ct.w = 0;
    ct.h = 0;
}

Gui::CachedTex Gui::make_text_tex(TTF_Font* font, const std::string& text, SDL_Color col) {
    CachedTex ct{};
    if (!font || !ren_ || text.empty()) return ct;
    SDL_Surface* surf = TTF_RenderUTF8_Blended(font, text.c_str(), col);
    if (!surf) return ct;
    ct.tex = SDL_CreateTextureFromSurface(ren_, surf);
    if (ct.tex) {
        SDL_SetTextureBlendMode(ct.tex, SDL_BLENDMODE_BLEND);
        ct.w = surf->w;
        ct.h = surf->h;
    }
    SDL_FreeSurface(surf);
    return ct;
}

void Gui::init_cached_textures() {
    // 1. Soft radial glow texture (128x128) reused for ambient orb, switch aura & label glow
    constexpr int GLOW_S = 128;
    glow_tex_ = SDL_CreateTexture(ren_, SDL_PIXELFORMAT_ARGB8888, SDL_TEXTUREACCESS_STATIC, GLOW_S, GLOW_S);
    if (glow_tex_) {
        SDL_SetTextureBlendMode(glow_tex_, SDL_BLENDMODE_BLEND);
        std::vector<uint32_t> gpix(GLOW_S * GLOW_S);
        const float half = (GLOW_S - 1) * 0.5f;
        for (int y = 0; y < GLOW_S; ++y) {
            float dy = (y - half) / half;
            for (int x = 0; x < GLOW_S; ++x) {
                float dx = (x - half) / half;
                float r2 = dx * dx + dy * dy;
                float a = 0.0f;
                if (r2 < 1.0f) {
                    float falloff = std::exp(-4.2f * r2);
                    float edge = clampf((1.0f - std::sqrt(r2)) * 3.5f, 0.0f, 1.0f);
                    a = falloff * edge;
                }
                gpix[y * GLOW_S + x] = pack_argb(to_u8(a * 255.0f), 255, 255, 255);
            }
        }
        SDL_UpdateTexture(glow_tex_, nullptr, gpix.data(), GLOW_S * static_cast<int>(sizeof(uint32_t)));
    }

    // 2. Streaming texture for the animated liquid toggle switch
    switch_pixels_.assign(SW_W * SW_H, 0);
    switch_tex_ = SDL_CreateTexture(ren_, SDL_PIXELFORMAT_ARGB8888, SDL_TEXTUREACCESS_STREAMING, SW_W, SW_H);
    if (switch_tex_) {
        SDL_SetTextureBlendMode(switch_tex_, SDL_BLENDMODE_BLEND);
    }

    // 3. Cached white text textures for 60 FPS main screen (color/alpha modulated at draw time)
    tex_label_nintendo_ = make_text_tex(font_xxl_, "Nintendo", {255, 255, 255, 255});
    tex_label_overture_ = make_text_tex(font_xxl_, "OvertureNX", {255, 255, 255, 255});
    tex_btn_settings_   = make_text_tex(font_md_, "Ajustes", COL_TEXT);
    tex_btn_exit_       = make_text_tex(font_sm_, "[+] Salir", COL_MUTED);
    tex_main_hints_     = make_text_tex(font_sm_, "[Izq/Der o A] Cambiar modo    [-] Ajustes    [+] Salir", COL_DIM);
}

void Gui::shutdown() {
    destroy_cached_tex(tex_label_nintendo_);
    destroy_cached_tex(tex_label_overture_);
    destroy_cached_tex(tex_btn_settings_);
    destroy_cached_tex(tex_btn_exit_);
    destroy_cached_tex(tex_main_hints_);
    destroy_cached_tex(tex_inline_title_);
    destroy_cached_tex(tex_inline_sub_);
    inline_title_key_.clear();
    inline_sub_key_.clear();

    if (switch_tex_) { SDL_DestroyTexture(switch_tex_); switch_tex_ = nullptr; }
    if (glow_tex_)   { SDL_DestroyTexture(glow_tex_);   glow_tex_ = nullptr; }
    switch_pixels_.clear();

    if (font_xxl_) { TTF_CloseFont(font_xxl_); font_xxl_ = nullptr; }
    if (font_xl_)  { TTF_CloseFont(font_xl_);  font_xl_ = nullptr; }
    if (font_lg_)  { TTF_CloseFont(font_lg_);  font_lg_ = nullptr; }
    if (font_md_)  { TTF_CloseFont(font_md_);  font_md_ = nullptr; }
    if (font_sm_)  { TTF_CloseFont(font_sm_);  font_sm_ = nullptr; }
    if (ren_) { SDL_DestroyRenderer(ren_); ren_ = nullptr; }
    if (win_) { SDL_DestroyWindow(win_); win_ = nullptr; }
    if (ttf_inited_) { TTF_Quit(); ttf_inited_ = false; }
    if (sdl_inited_) { SDL_Quit(); sdl_inited_ = false; }
    if (pl_inited_)  { plExit(); pl_inited_ = false; }
}

void Gui::compute_layout() {
    // Main screen: central liquid switch + flanking labels
    const int cx = SCREEN_W / 2;
    const int cy = SCREEN_H / 2;
    switch_rect_ = {cx - SW_W / 2, cy - SW_H / 2, SW_W, SW_H};

    const int gap = 54;
    int lw = (tex_label_nintendo_.w > 0) ? tex_label_nintendo_.w : 210;
    int lh = (tex_label_nintendo_.h > 0) ? tex_label_nintendo_.h : 56;
    label_nintendo_rect_ = {switch_rect_.x - gap - lw - 16, cy - lh / 2 - 12, lw + 32, lh + 24};

    int rw = (tex_label_overture_.w > 0) ? tex_label_overture_.w : 270;
    int rh = (tex_label_overture_.h > 0) ? tex_label_overture_.h : 56;
    label_overture_rect_ = {switch_rect_.x + switch_rect_.w + gap - 16, cy - rh / 2 - 12, rw + 32, rh + 24};

    // Main screen top-right discreet Settings button & bottom-right Exit button
    settings_btn_rect_ = {SCREEN_W - 36 - 146, 26, 146, 46};
    main_exit_btn_     = {SCREEN_W - 36 - 118, SCREEN_H - 26 - 38, 118, 38};

    // Confirmation warning modal (compact & minimalist, matching overture_nx.html)
    confirm_card_rect_ = {360, 232, 560, 256};
    confirm_btns_[0]   = {524, 412, 150, 48}; // Cancelar
    confirm_btns_[1]   = {690, 412, 200, 48}; // Aplicar y Reiniciar

    // Fullscreen Settings view
    settings_back_btn_ = {SCREEN_W - 40 - 122, 23, 122, 42};
    int sy = 132;
    for (int i = 0; i < 3; ++i) {
        settings_cards_[i] = {42, sy, 718, 108};
        sy += 126;
    }
    settings_exit_btn_ = {1118, 668, 128, 40};

    // Advanced modal over Settings
    adv_modal_rect_ = {176, 80, 928, 566};
    int ay = 164;
    for (int i = 0; i < 4; ++i) {
        adv_cards_[i] = {210, ay, 860, 66};
        ay += 76;
    }
}

void Gui::sync_mode_immediate(bool active_mode) {
    last_active_mode_ = active_mode;
    anim_mode_t_ = active_mode ? 1.0f : 0.0f;
    anim_thumb_t_ = anim_mode_t_;
    anim_slosh_ = 0.0f;
}

void Gui::trigger_slosh() {
    anim_slosh_ = 1.0f;
}

void Gui::update_animation(float dt_sec, bool active_mode) {
    dt_sec = clampf(dt_sec, 0.001f, 0.05f);
    anim_time_ += dt_sec;

    if (active_mode != last_active_mode_) {
        last_active_mode_ = active_mode;
        anim_slosh_ = 1.0f;
    }

    float target = active_mode ? 1.0f : 0.0f;
    float mode_speed = 1.0f - std::exp(-5.5f * dt_sec);
    float thumb_speed = 1.0f - std::exp(-8.5f * dt_sec);
    anim_mode_t_ = lerpf(anim_mode_t_, target, mode_speed);
    anim_thumb_t_ = lerpf(anim_thumb_t_, target, thumb_speed);

    if (std::fabs(anim_mode_t_ - target) < 0.001f) anim_mode_t_ = target;
    if (std::fabs(anim_thumb_t_ - target) < 0.001f) anim_thumb_t_ = target;

    if (anim_slosh_ > 0.0f) {
        anim_slosh_ = std::max(0.0f, anim_slosh_ - dt_sec * 1.45f);
    }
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

void Gui::draw_gear_icon(int cx, int cy, SDL_Color col, SDL_Color bg_col) {
    // 8 teeth around gear circumference
    for (int i = 0; i < 8; ++i) {
        float ang = i * (PI_F * 0.25f);
        int tx = cx + static_cast<int>(std::round(std::cos(ang) * 8.5f));
        int ty = cy + static_cast<int>(std::round(std::sin(ang) * 8.5f));
        fill_circle(tx, ty, 2, col);
    }
    fill_circle(cx, cy, 7, col);
    fill_circle(cx, cy, 3, bg_col);
}

void Gui::draw_warning_icon(int cx, int cy, SDL_Color col) {
    // Crisp triangle outline + exclamation mark
    const int top_y = cy - 11;
    const int bot_y = cy + 10;
    const int half_w = 12;

    SDL_SetRenderDrawColor(ren_, col.r, col.g, col.b, col.a);
    for (int t = 0; t < 2; ++t) {
        SDL_RenderDrawLine(ren_, cx, top_y + t, cx - half_w + t, bot_y);
        SDL_RenderDrawLine(ren_, cx, top_y + t, cx + half_w - t, bot_y);
        SDL_RenderDrawLine(ren_, cx - half_w, bot_y - t, cx + half_w, bot_y - t);
    }
    SDL_Rect bar{cx - 1, cy - 4, 3, 8};
    SDL_RenderFillRect(ren_, &bar);
    SDL_Rect dot{cx - 1, cy + 6, 3, 3};
    SDL_RenderFillRect(ren_, &dot);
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
    fill_circle(cx - 4, cy, 20, COL_NINTENDO);
    fill_circle(cx + 4, cy, 20, COL_OVERTURE);
    fill_circle(cx, cy, 13, COL_HEADER);
    SDL_SetRenderDrawColor(ren_, COL_NINTENDO.r, COL_NINTENDO.g, COL_NINTENDO.b, 255);
    SDL_Rect ljoy{cx - 7, cy - 8, 5, 16};
    SDL_RenderFillRect(ren_, &ljoy);
    SDL_SetRenderDrawColor(ren_, COL_OVERTURE.r, COL_OVERTURE.g, COL_OVERTURE.b, 255);
    SDL_Rect rjoy{cx + 2, cy - 8, 5, 16};
    SDL_RenderFillRect(ren_, &rjoy);
}

// =========================================================================
// LIQUID / WATER TOGGLE SWITCH PROCEDURAL RENDERER (60 FPS, ANTI-ALIASED)
// =========================================================================
void Gui::update_liquid_switch_texture() {
    if (!switch_tex_) return;

    const float t = anim_mode_t_;
    const float slosh = anim_slosh_;

    // Interpolated palette (Nintendo Red <-> OvertureNX Cyan)
    const float back_r = lerpf(static_cast<float>(COL_NINTENDO_LT.r), static_cast<float>(COL_OVERTURE_LT.r), t);
    const float back_g = lerpf(static_cast<float>(COL_NINTENDO_LT.g), static_cast<float>(COL_OVERTURE_LT.g), t);
    const float back_b = lerpf(static_cast<float>(COL_NINTENDO_LT.b), static_cast<float>(COL_OVERTURE_LT.b), t);

    const float front_r = lerpf(static_cast<float>(COL_NINTENDO.r), static_cast<float>(COL_OVERTURE.r), t);
    const float front_g = lerpf(static_cast<float>(COL_NINTENDO.g), static_cast<float>(COL_OVERTURE.g), t);
    const float front_b = lerpf(static_cast<float>(COL_NINTENDO.b), static_cast<float>(COL_OVERTURE.b), t);

    const float brd_r = lerpf(255.0f, 56.0f, t);
    const float brd_g = lerpf(69.0f, 232.0f, t);
    const float brd_b = lerpf(84.0f, 255.0f, t);

    // Precompute wave heights per column X (240 samples)
    float wave_back[SW_W];
    float wave_front[SW_W];
    const float speed_boost = 1.0f + slosh * 1.6f;
    const float ph_back  = anim_time_ * 1.45f * speed_boost;
    const float ph_front = anim_time_ * 2.35f * speed_boost;
    const float surge = std::sin(slosh * PI_F * 2.0f) * 9.0f * slosh;
    const float amp_boost = 1.0f + slosh * 0.75f;

    for (int x = 0; x < SW_W; ++x) {
        float nx = static_cast<float>(x) / static_cast<float>(SW_W);
        // Back wave (slower, opposite direction, sits slightly higher)
        wave_back[x] = 37.0f - surge
                     + 7.2f * amp_boost * std::sin(nx * 2.0f * PI_F * 1.55f - ph_back)
                     + 2.8f * std::sin(nx * 2.0f * PI_F * 3.1f + ph_back * 0.65f);
        // Front wave (faster, richer crest)
        wave_front[x] = 44.0f - surge * 1.15f
                      + 8.4f * amp_boost * std::sin(nx * 2.0f * PI_F * 1.35f + ph_front)
                      + 3.0f * std::cos(nx * 2.0f * PI_F * 2.7f + ph_front * 1.25f);
    }

    // Precompute vertical glassy reflection gradient (114 rows)
    float gloss_add[SW_H];
    float gloss_mul[SW_H];
    for (int y = 0; y < SW_H; ++y) {
        float ny = static_cast<float>(y) / static_cast<float>(SW_H - 1);
        float add = 0.0f;
        float mul = 1.0f;
        if (ny < 0.36f) {
            add = lerpf(0.28f, 0.06f, ny / 0.36f);
        } else if (ny < 0.56f) {
            add = lerpf(0.06f, 0.0f, (ny - 0.36f) / 0.20f);
        } else {
            mul = lerpf(1.0f, 0.74f, (ny - 0.56f) / 0.44f);
        }
        gloss_add[y] = add;
        gloss_mul[y] = mul;
    }

    // Capsule SDF constants
    constexpr float cy = (SW_H - 1) * 0.5f;   // 56.5
    constexpr float r_out = 56.0f;
    constexpr float r_brd = 54.0f;            // 2px tinted outer border
    constexpr float r_ch  = 50.0f;            // 6px total outer shell padding
    constexpr float xL = r_out;               // 56.0
    constexpr float xR = SW_W - 1 - r_out;    // 183.0

    // Pass 1: Capsule shell + liquid chamber + dual waves + gloss
    for (int y = 0; y < SW_H; ++y) {
        const float fy = static_cast<float>(y);
        const float dy = fy - cy;
        const float dy2 = dy * dy;
        const float g_add = gloss_add[y];
        const float g_mul = gloss_mul[y];
        uint32_t* row = &switch_pixels_[y * SW_W];

        for (int x = 0; x < SW_W; ++x) {
            const float fx = static_cast<float>(x);
            float dx = 0.0f;
            if (fx < xL) dx = xL - fx;
            else if (fx > xR) dx = fx - xR;

            const float dist = std::sqrt(dx * dx + dy2);
            const float a_out = clampf(r_out - dist + 0.5f, 0.0f, 1.0f);
            if (a_out <= 0.0f) {
                row[x] = 0;
                continue;
            }

            // Outer rim base (#0f172a) with subtle tinted outer edge
            float rim_t = clampf((dist - r_brd + 0.5f) / 2.0f, 0.0f, 1.0f);
            float r = lerpf(15.0f, brd_r, rim_t * 0.45f);
            float g = lerpf(23.0f, brd_g, rim_t * 0.45f);
            float b = lerpf(42.0f, brd_b, rim_t * 0.45f);

            // Inner liquid chamber
            const float a_ch = clampf(r_ch - dist + 0.5f, 0.0f, 1.0f);
            if (a_ch > 0.0f) {
                // Dark liquid chamber backdrop (#090e1a)
                float cr = 9.0f;
                float cg = 14.0f;
                float cb = 26.0f;

                // Back wave layer (alpha ~0.58)
                const float wb = clampf((fy - wave_back[x]) * 0.7f + 0.5f, 0.0f, 1.0f);
                if (wb > 0.0f) {
                    const float wa = wb * 0.58f;
                    cr = lerpf(cr, back_r, wa);
                    cg = lerpf(cg, back_g, wa);
                    cb = lerpf(cb, back_b, wa);
                }

                // Front wave layer (alpha ~0.92 + bright surface crest highlight)
                const float df = fy - wave_front[x];
                const float wf = clampf(df * 0.75f + 0.5f, 0.0f, 1.0f);
                if (wf > 0.0f) {
                    const float wa = wf * 0.92f;
                    // Subtle deeper gradient near bottom of liquid
                    float depth = clampf(df / 65.0f, 0.0f, 1.0f);
                    float fr = front_r * lerpf(1.06f, 0.72f, depth);
                    float fg = front_g * lerpf(1.06f, 0.72f, depth);
                    float fb = front_b * lerpf(1.06f, 0.72f, depth);
                    cr = lerpf(cr, fr, wa);
                    cg = lerpf(cg, fg, wa);
                    cb = lerpf(cb, fb, wa);

                    // Luminous liquid meniscus crest (2px bright rim on top of front wave)
                    if (df > -0.6f && df < 2.4f) {
                        float crest = (1.0f - std::fabs(df - 0.8f) / 1.6f) * 0.36f;
                        if (crest > 0.0f) {
                            cr = lerpf(cr, 255.0f, crest);
                            cg = lerpf(cg, 255.0f, crest);
                            cb = lerpf(cb, 255.0f, crest);
                        }
                    }
                }

                // Glassy reflection + subtle inner shadow along capsule border
                float inset = clampf((dist - (r_ch - 10.0f)) / 10.0f, 0.0f, 1.0f);
                float shade = g_mul * lerpf(1.0f, 0.72f, inset * inset);
                cr = cr * shade + 255.0f * g_add;
                cg = cg * shade + 255.0f * g_add;
                cb = cb * shade + 255.0f * g_add;

                r = lerpf(r, cr, a_ch);
                g = lerpf(g, cg, a_ch);
                b = lerpf(b, cb, a_ch);
            }

            row[x] = pack_argb(to_u8(a_out * 255.0f), to_u8(r), to_u8(g), to_u8(b));
        }
    }

    // Pass 2: 5 floating translucent bubbles inside the liquid (tiny bounding boxes)
    struct BubbleDef { float x_frac, radius, dur, delay, drift; };
    static constexpr BubbleDef BUBBLES[5] = {
        {0.17f, 3.6f, 2.9f, 0.1f,  6.0f},
        {0.34f, 2.6f, 3.4f, 0.9f, -5.0f},
        {0.52f, 4.4f, 3.1f, 1.6f,  8.0f},
        {0.69f, 3.1f, 2.7f, 0.4f, -7.0f},
        {0.83f, 2.5f, 3.7f, 2.1f,  5.0f},
    };

    for (const auto& bdef : BUBBLES) {
        float prog = std::fmod(anim_time_ + bdef.delay, bdef.dur) / bdef.dur;
        float bx = bdef.x_frac * SW_W + bdef.drift * prog;
        float by = (SW_H - 8.0f) - prog * 86.0f;
        float br = bdef.radius * lerpf(0.65f, 1.15f, prog);

        float alpha = 0.0f;
        if (prog < 0.18f) alpha = lerpf(0.0f, 0.70f, prog / 0.18f);
        else if (prog < 0.80f) alpha = lerpf(0.70f, 0.42f, (prog - 0.18f) / 0.62f);
        else alpha = lerpf(0.42f, 0.0f, (prog - 0.80f) / 0.20f);

        int bxi = static_cast<int>(clampf(bx, 0.0f, static_cast<float>(SW_W - 1)));
        if (by < wave_back[bxi] + 2.0f || alpha <= 0.01f) continue;

        int min_x = std::max(0, static_cast<int>(std::floor(bx - br - 1.0f)));
        int max_x = std::min(SW_W - 1, static_cast<int>(std::ceil(bx + br + 1.0f)));
        int min_y = std::max(0, static_cast<int>(std::floor(by - br - 1.0f)));
        int max_y = std::min(SW_H - 1, static_cast<int>(std::ceil(by + br + 1.0f)));

        for (int y = min_y; y <= max_y; ++y) {
            float dy_c = static_cast<float>(y) - cy;
            for (int x = min_x; x <= max_x; ++x) {
                float dx_c = (x < xL) ? (xL - x) : (x > xR ? (x - xR) : 0.0f);
                float dist_ch = std::sqrt(dx_c * dx_c + dy_c * dy_c);
                if (dist_ch >= r_ch - 0.5f) continue;

                float bdx = static_cast<float>(x) - bx;
                float bdy = static_cast<float>(y) - by;
                float bd = std::sqrt(bdx * bdx + bdy * bdy);
                float cov = clampf(br - bd + 0.5f, 0.0f, 1.0f);
                if (cov <= 0.0f) continue;

                // Bright highlight offset top-left
                float hx = (bdx + br * 0.35f) / br;
                float hy = (bdy + br * 0.35f) / br;
                float hl = clampf(1.0f - std::sqrt(hx * hx + hy * hy), 0.0f, 1.0f);
                float ba = cov * alpha * lerpf(0.22f, 0.88f, hl);

                uint32_t p = switch_pixels_[y * SW_W + x];
                uint8_t pa = static_cast<uint8_t>((p >> 24) & 0xFF);
                float pr = static_cast<float>((p >> 16) & 0xFF);
                float pg = static_cast<float>((p >> 8) & 0xFF);
                float pb = static_cast<float>(p & 0xFF);
                pr = lerpf(pr, 255.0f, ba);
                pg = lerpf(pg, 255.0f, ba);
                pb = lerpf(pb, 255.0f, ba);
                switch_pixels_[y * SW_W + x] = pack_argb(pa, to_u8(pr), to_u8(pg), to_u8(pb));
            }
        }
    }

    // Pass 3: Sliding white 3D Thumb with drop shadow + glowing mode jewel dot
    const float thumb_x = lerpf(56.0f, SW_W - 1 - 56.0f, anim_thumb_t_);
    const float thumb_y = cy;
    constexpr float thumb_r = 42.0f;
    constexpr float jewel_r = 10.2f; // ~24% of 84px thumb diameter

    const int tmin_x = std::max(0, static_cast<int>(std::floor(thumb_x - thumb_r - 8.0f)));
    const int tmax_x = std::min(SW_W - 1, static_cast<int>(std::ceil(thumb_x + thumb_r + 8.0f)));
    const int tmin_y = std::max(0, static_cast<int>(std::floor(thumb_y - thumb_r - 8.0f)));
    const int tmax_y = std::min(SW_H - 1, static_cast<int>(std::ceil(thumb_y + thumb_r + 10.0f)));

    for (int y = tmin_y; y <= tmax_y; ++y) {
        const float fy = static_cast<float>(y);
        const float dy_c = fy - cy;
        for (int x = tmin_x; x <= tmax_x; ++x) {
            const float fx = static_cast<float>(x);
            float dx_c = (fx < xL) ? (xL - fx) : (fx > xR ? (fx - xR) : 0.0f);
            float dist_out = std::sqrt(dx_c * dx_c + dy_c * dy_c);
            if (dist_out > r_out + 0.5f) continue;

            uint32_t p = switch_pixels_[y * SW_W + x];
            uint8_t pa = static_cast<uint8_t>((p >> 24) & 0xFF);
            if (pa == 0) continue;
            float pr = static_cast<float>((p >> 16) & 0xFF);
            float pg = static_cast<float>((p >> 8) & 0xFF);
            float pb = static_cast<float>(p & 0xFF);

            // Soft drop shadow beneath thumb
            const float sdx = fx - thumb_x;
            const float sdy = fy - (thumb_y + 4.0f);
            const float sdist = std::sqrt(sdx * sdx + sdy * sdy);
            if (sdist < thumb_r + 6.5f) {
                float sh = clampf((thumb_r + 6.5f - sdist) / 7.5f, 0.0f, 1.0f);
                float darken = 1.0f - sh * sh * 0.42f;
                pr *= darken;
                pg *= darken;
                pb *= darken;
            }

            // Thumb body
            const float tdx = fx - thumb_x;
            const float tdy = fy - thumb_y;
            const float tdist = std::sqrt(tdx * tdx + tdy * tdy);
            const float cov = clampf(thumb_r - tdist + 0.5f, 0.0f, 1.0f);
            if (cov > 0.0f) {
                // Radial 3D sphere gradient (highlight top-left -> #e2e8f0 -> #cbd5e1)
                float lx = (tdx + thumb_r * 0.34f) / (thumb_r * 1.35f);
                float ly = (tdy + thumb_r * 0.36f) / (thumb_r * 1.35f);
                float ld = clampf(std::sqrt(lx * lx + ly * ly), 0.0f, 1.0f);

                float tr, tg, tb;
                if (ld < 0.68f) {
                    float k = ld / 0.68f;
                    tr = lerpf(255.0f, 226.0f, k);
                    tg = lerpf(255.0f, 232.0f, k);
                    tb = lerpf(255.0f, 240.0f, k);
                } else {
                    float k = (ld - 0.68f) / 0.32f;
                    tr = lerpf(226.0f, 198.0f, k);
                    tg = lerpf(232.0f, 208.0f, k);
                    tb = lerpf(240.0f, 222.0f, k);
                }

                // Subtle top specular rim + bottom inset shading
                if (tdist > thumb_r - 3.0f) {
                    if (tdy < 0.0f) {
                        float rim = clampf((-tdy / thumb_r) * 0.55f, 0.0f, 0.55f);
                        tr = lerpf(tr, 255.0f, rim);
                        tg = lerpf(tg, 255.0f, rim);
                        tb = lerpf(tb, 255.0f, rim);
                    } else {
                        float rim = clampf((tdy / thumb_r) * 0.25f, 0.0f, 0.25f);
                        tr *= (1.0f - rim);
                        tg *= (1.0f - rim);
                        tb *= (1.0f - rim);
                    }
                }

                // Soft colored aura around center jewel
                if (tdist < jewel_r + 10.0f) {
                    float glow = clampf(1.0f - (tdist - jewel_r) / 10.0f, 0.0f, 1.0f);
                    float ga = glow * glow * 0.38f;
                    tr = lerpf(tr, front_r, ga);
                    tg = lerpf(tg, front_g, ga);
                    tb = lerpf(tb, front_b, ga);
                }

                // Crisp center jewel dot
                const float jcov = clampf(jewel_r - tdist + 0.5f, 0.0f, 1.0f);
                if (jcov > 0.0f) {
                    float jhl = clampf(1.0f - std::sqrt((tdx + 2.5f) * (tdx + 2.5f) + (tdy + 2.5f) * (tdy + 2.5f)) / jewel_r, 0.0f, 1.0f);
                    float jr = lerpf(front_r, 255.0f, jhl * 0.28f);
                    float jg = lerpf(front_g, 255.0f, jhl * 0.28f);
                    float jb = lerpf(front_b, 255.0f, jhl * 0.28f);
                    tr = lerpf(tr, jr, jcov);
                    tg = lerpf(tg, jg, jcov);
                    tb = lerpf(tb, jb, jcov);
                }

                pr = lerpf(pr, tr, cov);
                pg = lerpf(pg, tg, cov);
                pb = lerpf(pb, tb, cov);
            }

            switch_pixels_[y * SW_W + x] = pack_argb(pa, to_u8(pr), to_u8(pg), to_u8(pb));
        }
    }

    SDL_UpdateTexture(switch_tex_, nullptr, switch_pixels_.data(), SW_W * static_cast<int>(sizeof(uint32_t)));
}

// =========================================================================
// 1. ULTRA-CLEAN MAIN SCREEN (NINTENDO  [LIQUID SWITCH]  OVERTURENX)
// =========================================================================
void Gui::draw_main_screen(const SystemStatus& /*st*/, const UIState& ui) {
    SDL_SetRenderDrawColor(ren_, COL_MAIN_BG.r, COL_MAIN_BG.g, COL_MAIN_BG.b, 255);
    SDL_RenderClear(ren_);

    const float t = anim_mode_t_;
    const uint8_t orb_r = to_u8(lerpf(static_cast<float>(COL_NINTENDO.r), static_cast<float>(COL_OVERTURE.r), t));
    const uint8_t orb_g = to_u8(lerpf(static_cast<float>(COL_NINTENDO.g), static_cast<float>(COL_OVERTURE.g), t));
    const uint8_t orb_b = to_u8(lerpf(static_cast<float>(COL_NINTENDO.b), static_cast<float>(COL_OVERTURE.b), t));

    // Ambient center glow orb (soft radial backdrop)
    if (glow_tex_) {
        SDL_SetTextureColorMod(glow_tex_, orb_r, orb_g, orb_b);
        SDL_SetTextureAlphaMod(glow_tex_, 74);
        SDL_Rect orb_dst{SCREEN_W / 2 - 480, SCREEN_H / 2 - 480, 960, 960};
        SDL_RenderCopy(ren_, glow_tex_, nullptr, &orb_dst);

        // Switch drop-glow aura matching box-shadow in HTML
        SDL_SetTextureAlphaMod(glow_tex_, 92);
        SDL_Rect sw_glow{switch_rect_.x - 84, switch_rect_.y - 54, switch_rect_.w + 168, switch_rect_.h + 122};
        SDL_RenderCopy(ren_, glow_tex_, nullptr, &sw_glow);
    }

    // Update & render animated liquid switch
    update_liquid_switch_texture();
    if (switch_tex_) {
        SDL_Rect dst{switch_rect_.x, switch_rect_.y, switch_rect_.w, switch_rect_.h};
        SDL_RenderCopy(ren_, switch_tex_, nullptr, &dst);
    }

    // Flanking labels: "Nintendo" (left) and "OvertureNX" (right)
    const int cy = SCREEN_H / 2;
    const int gap = 54;

    // Left: Nintendo (active when t -> 0)
    if (tex_label_nintendo_.tex) {
        const float act = 1.0f - t;
        const float scale = lerpf(0.97f, 1.03f, act);
        const int dw = static_cast<int>(std::round(tex_label_nintendo_.w * scale));
        const int dh = static_cast<int>(std::round(tex_label_nintendo_.h * scale));
        const int dx = switch_rect_.x - gap - dw;
        const int dy = cy - dh / 2;

        if (glow_tex_ && act > 0.05f) {
            SDL_SetTextureColorMod(glow_tex_, COL_NINTENDO.r, COL_NINTENDO.g, COL_NINTENDO.b);
            SDL_SetTextureAlphaMod(glow_tex_, to_u8(act * 110.0f));
            SDL_Rect lg{dx - 46, dy - 38, dw + 92, dh + 76};
            SDL_RenderCopy(ren_, glow_tex_, nullptr, &lg);
        }

        const uint8_t lr = to_u8(lerpf(100.0f, 255.0f, act));
        const uint8_t lg = to_u8(lerpf(116.0f, 255.0f, act));
        const uint8_t lb = to_u8(lerpf(139.0f, 255.0f, act));
        const uint8_t la = to_u8(lerpf(126.0f, 255.0f, act));
        SDL_SetTextureColorMod(tex_label_nintendo_.tex, lr, lg, lb);
        SDL_SetTextureAlphaMod(tex_label_nintendo_.tex, la);
        SDL_Rect dst{dx, dy, dw, dh};
        SDL_RenderCopy(ren_, tex_label_nintendo_.tex, nullptr, &dst);
    }

    // Right: OvertureNX (active when t -> 1)
    if (tex_label_overture_.tex) {
        const float act = t;
        const float scale = lerpf(0.97f, 1.03f, act);
        const int dw = static_cast<int>(std::round(tex_label_overture_.w * scale));
        const int dh = static_cast<int>(std::round(tex_label_overture_.h * scale));
        const int dx = switch_rect_.x + switch_rect_.w + gap;
        const int dy = cy - dh / 2;

        if (glow_tex_ && act > 0.05f) {
            SDL_SetTextureColorMod(glow_tex_, COL_OVERTURE.r, COL_OVERTURE.g, COL_OVERTURE.b);
            SDL_SetTextureAlphaMod(glow_tex_, to_u8(act * 115.0f));
            SDL_Rect rg{dx - 46, dy - 38, dw + 92, dh + 76};
            SDL_RenderCopy(ren_, glow_tex_, nullptr, &rg);
        }

        const uint8_t rr = to_u8(lerpf(100.0f, 255.0f, act));
        const uint8_t rg = to_u8(lerpf(116.0f, 255.0f, act));
        const uint8_t rb = to_u8(lerpf(139.0f, 255.0f, act));
        const uint8_t ra = to_u8(lerpf(126.0f, 255.0f, act));
        SDL_SetTextureColorMod(tex_label_overture_.tex, rr, rg, rb);
        SDL_SetTextureAlphaMod(tex_label_overture_.tex, ra);
        SDL_Rect dst{dx, dy, dw, dh};
        SDL_RenderCopy(ren_, tex_label_overture_.tex, nullptr, &dst);
    }

    // Inline status / progress / countdown directly below the liquid switch
    draw_main_inline_status(ui);

    const bool transition_locked =
        (ui.main_status_phase == MainStatusPhase::Working ||
         ui.main_status_phase == MainStatusPhase::Switching ||
         ui.main_status_phase == MainStatusPhase::Countdown);

    if (!transition_locked) {
        // Top-right discreet Settings button (with gear icon + "Ajustes")
        {
            const bool sel = (ui.view == UIView::Main && ui.main_focus == 1);
            const SDL_Color fill = sel ? SDL_Color{24, 36, 61, 235} : SDL_Color{15, 23, 42, 185};
            const SDL_Color brd  = sel ? COL_OVERTURE : SDL_Color{51, 65, 85, 195};
            draw_rounded_rect(settings_btn_rect_.x, settings_btn_rect_.y,
                              settings_btn_rect_.w, settings_btn_rect_.h,
                              14, fill, brd, sel ? 2 : 1);

            const int gear_cx = settings_btn_rect_.x + 26;
            const int gear_cy = settings_btn_rect_.y + settings_btn_rect_.h / 2;
            draw_gear_icon(gear_cx, gear_cy, sel ? COL_OVERTURE_LT : COL_TEXT, fill);

            if (tex_btn_settings_.tex) {
                SDL_Rect td{settings_btn_rect_.x + 48,
                            settings_btn_rect_.y + (settings_btn_rect_.h - tex_btn_settings_.h) / 2,
                            tex_btn_settings_.w, tex_btn_settings_.h};
                SDL_RenderCopy(ren_, tex_btn_settings_.tex, nullptr, &td);
            }
        }

        // Subtle unobtrusive Joy-Con hint (bottom-left) + discreet [+] Salir button (bottom-right)
        if (tex_main_hints_.tex) {
            SDL_SetTextureAlphaMod(tex_main_hints_.tex, 165);
            SDL_Rect hd{36, SCREEN_H - 26 - tex_main_hints_.h - 8, tex_main_hints_.w, tex_main_hints_.h};
            SDL_RenderCopy(ren_, tex_main_hints_.tex, nullptr, &hd);
        }

        {
            const SDL_Color fill = {15, 23, 42, 165};
            const SDL_Color brd  = {51, 65, 85, 165};
            draw_rounded_rect(main_exit_btn_.x, main_exit_btn_.y,
                              main_exit_btn_.w, main_exit_btn_.h, 12, fill, brd, 1);
            if (tex_btn_exit_.tex) {
                SDL_Rect ed{main_exit_btn_.x + (main_exit_btn_.w - tex_btn_exit_.w) / 2,
                            main_exit_btn_.y + (main_exit_btn_.h - tex_btn_exit_.h) / 2,
                            tex_btn_exit_.w, tex_btn_exit_.h};
                SDL_RenderCopy(ren_, tex_btn_exit_.tex, nullptr, &ed);
            }
        }
    }
}

void Gui::draw_main_inline_status(const UIState& ui) {
    if (ui.main_status_phase == MainStatusPhase::Idle) {
        return;
    }

    const int cx = SCREEN_W / 2;
    const bool to_ov = ui.main_status_target_overture;
    const SDL_Color accent    = to_ov ? COL_OVERTURE : COL_NINTENDO;
    const SDL_Color accent_lt = to_ov ? COL_OVERTURE_LT : COL_NINTENDO_LT;

    auto ensure_cached = [&](CachedTex& ct, std::string& key_store, const std::string& key,
                             TTF_Font* font, const std::string& text, SDL_Color col) {
        if (key_store != key) {
            destroy_cached_tex(ct);
            key_store = key;
            if (!text.empty()) {
                ct = make_text_tex(font, text, col);
            }
        }
    };

    if (ui.main_status_phase == MainStatusPhase::Working ||
        ui.main_status_phase == MainStatusPhase::Switching) {
        const bool is_working = (ui.main_status_phase == MainStatusPhase::Working);
        const SDL_Color title_col = is_working ? COL_TEXT : accent_lt;
        std::string tkey = std::string(is_working ? "W|" : "S|") + (to_ov ? "1|" : "0|") + ui.main_status_title;
        ensure_cached(tex_inline_title_, inline_title_key_, tkey, font_lg_, ui.main_status_title, title_col);

        std::string skey = std::string("SUB|") + ui.main_status_sub;
        ensure_cached(tex_inline_sub_, inline_sub_key_, skey, font_sm_, ui.main_status_sub, COL_MUTED);

        const int title_y = 472;
        if (tex_inline_title_.tex) {
            const int dot_gap = 14;
            const int dot_r = 5;
            const int total_w = dot_r * 2 + dot_gap + tex_inline_title_.w;
            const int start_x = cx - total_w / 2;
            const int dot_cx = start_x + dot_r;
            const int dot_cy = title_y + tex_inline_title_.h / 2;

            // Pulsing live indicator dot while working, solid bright dot when switching
            float pulse = is_working ? (0.55f + 0.45f * std::sin(anim_time_ * 7.5f)) : 1.0f;
            if (glow_tex_) {
                SDL_SetTextureColorMod(glow_tex_, accent_lt.r, accent_lt.g, accent_lt.b);
                SDL_SetTextureAlphaMod(glow_tex_, to_u8(pulse * 170.0f));
                SDL_Rect dg{dot_cx - 16, dot_cy - 16, 32, 32};
                SDL_RenderCopy(ren_, glow_tex_, nullptr, &dg);
            }
            SDL_Color dot_col = {accent_lt.r, accent_lt.g, accent_lt.b, to_u8(lerpf(120.0f, 255.0f, pulse))};
            fill_circle(dot_cx, dot_cy, dot_r, dot_col);

            SDL_Rect td{start_x + dot_r * 2 + dot_gap, title_y, tex_inline_title_.w, tex_inline_title_.h};
            SDL_RenderCopy(ren_, tex_inline_title_.tex, nullptr, &td);
        }

        // Sleek inline progress bar below the step text
        const int bar_w = 380;
        const int bar_h = 8;
        const int bar_x = cx - bar_w / 2;
        const int bar_y = 516;
        draw_rounded_rect(bar_x, bar_y, bar_w, bar_h, 4,
                          SDL_Color{20, 30, 50, 220}, SDL_Color{51, 65, 85, 165}, 1);

        const float prog = clampf(ui.main_status_progress, 0.0f, 1.0f);
        const int fill_w = static_cast<int>(std::round((bar_w - 2) * prog));
        if (fill_w >= 6) {
            draw_rounded_rect(bar_x + 1, bar_y + 1, fill_w, bar_h - 2, 3, accent, accent, 0);
            if (glow_tex_) {
                SDL_SetTextureColorMod(glow_tex_, accent_lt.r, accent_lt.g, accent_lt.b);
                SDL_SetTextureAlphaMod(glow_tex_, 130);
                SDL_Rect tip_g{bar_x + fill_w - 18, bar_y - 12, 36, 32};
                SDL_RenderCopy(ren_, glow_tex_, nullptr, &tip_g);
            }
        }

        if (tex_inline_sub_.tex) {
            SDL_Rect sd{cx - tex_inline_sub_.w / 2, 536, tex_inline_sub_.w, tex_inline_sub_.h};
            SDL_RenderCopy(ren_, tex_inline_sub_.tex, nullptr, &sd);
        }
        return;
    }

    if (ui.main_status_phase == MainStatusPhase::Countdown) {
        std::string skey = std::string("CSUB|") + (to_ov ? "1|" : "0|") + ui.main_status_sub;
        ensure_cached(tex_inline_sub_, inline_sub_key_, skey, font_md_, ui.main_status_sub, accent_lt);

        std::string tkey = std::string("CTIT|") + ui.main_status_title;
        ensure_cached(tex_inline_title_, inline_title_key_, tkey, font_xl_, ui.main_status_title, COL_TEXT);

        if (tex_inline_sub_.tex) {
            SDL_Rect sd{cx - tex_inline_sub_.w / 2, 466, tex_inline_sub_.w, tex_inline_sub_.h};
            SDL_RenderCopy(ren_, tex_inline_sub_.tex, nullptr, &sd);
        }

        if (tex_inline_title_.tex) {
            SDL_Rect td{cx - tex_inline_title_.w / 2, 498, tex_inline_title_.w, tex_inline_title_.h};
            SDL_RenderCopy(ren_, tex_inline_title_.tex, nullptr, &td);
        }

        // Smooth 3-second countdown bar draining to zero
        const int bar_w = 380;
        const int bar_h = 8;
        const int bar_x = cx - bar_w / 2;
        const int bar_y = 546;
        draw_rounded_rect(bar_x, bar_y, bar_w, bar_h, 4,
                          SDL_Color{20, 30, 50, 220}, SDL_Color{51, 65, 85, 165}, 1);

        const float prog = clampf(ui.main_status_progress, 0.0f, 1.0f);
        const int fill_w = static_cast<int>(std::round((bar_w - 2) * prog));
        if (fill_w >= 6) {
            draw_rounded_rect(bar_x + 1, bar_y + 1, fill_w, bar_h - 2, 3, accent, accent, 0);
            if (glow_tex_) {
                SDL_SetTextureColorMod(glow_tex_, accent_lt.r, accent_lt.g, accent_lt.b);
                SDL_SetTextureAlphaMod(glow_tex_, 140);
                SDL_Rect tip_g{bar_x + fill_w - 18, bar_y - 12, 36, 32};
                SDL_RenderCopy(ren_, glow_tex_, nullptr, &tip_g);
            }
        }
        return;
    }

    if (ui.main_status_phase == MainStatusPhase::Error) {
        const std::string title = ui.main_status_title.empty() ? "No se pudo completar el cambio" : ui.main_status_title;
        const int tw = measure_text_w(font_md_, title);
        draw_text(font_md_, title, cx - tw / 2, 476, COL_NINTENDO_LT);

        if (!ui.main_status_sub.empty()) {
            const int max_w = 760;
            const int sw = std::min(measure_text_w(font_sm_, ui.main_status_sub), max_w);
            draw_text(font_sm_, ui.main_status_sub, cx - sw / 2, 508, COL_MUTED, max_w);
        }
    }
}

// =========================================================================
// 2. MINIMALIST CONFIRMATION WARNING MODAL (BEFORE REBOOT)
// =========================================================================
void Gui::draw_confirm_modal(const UIState& ui, bool to_overture) {
    // Dark backdrop over the liquid switch
    SDL_SetRenderDrawColor(ren_, 5, 8, 16, 200);
    SDL_Rect dim{0, 0, SCREEN_W, SCREEN_H};
    SDL_RenderFillRect(ren_, &dim);

    const auto& r = confirm_card_rect_;
    draw_rounded_rect(r.x, r.y, r.w, r.h, 20, COL_MODAL_BG, SDL_Color{71, 85, 105, 180}, 1);

    // Warning icon box (top-left inside modal)
    const SDL_Color icon_bg  = to_overture ? COL_CYAN_SOFT : COL_RED_SOFT;
    const SDL_Color icon_col = to_overture ? COL_OVERTURE_LT : COL_NINTENDO_LT;
    draw_rounded_rect(r.x + 28, r.y + 28, 48, 48, 14, icon_bg, icon_col, 1);
    draw_warning_icon(r.x + 52, r.y + 52, icon_col);

    // Minimalist Title & Brief Message (no long technical bullet lists)
    const std::string title = to_overture ? "¿Cambiar a OvertureNX?" : "¿Cambiar a Nintendo?";
    const std::string msg =
        "Se aplicarán los ajustes correspondientes y la consola se reiniciará automáticamente para completar el cambio.";

    draw_text(font_xl_, title, r.x + 92, r.y + 30, COL_TEXT);
    draw_text(font_md_, msg, r.x + 92, r.y + 72, COL_MUTED, r.w - 122);

    // Subtle divider above buttons
    SDL_SetRenderDrawColor(ren_, COL_DIVIDER.r, COL_DIVIDER.g, COL_DIVIDER.b, 200);
    SDL_RenderDrawLine(ren_, r.x + 28, r.y + 166, r.x + r.w - 28, r.y + 166);

    // Button 0 (left): Cancelar
    {
        const auto& b = confirm_btns_[0];
        const bool sel = (ui.confirm_sel == 0);
        draw_rounded_rect(b.x, b.y, b.w, b.h, 12,
                          sel ? COL_BTN_SLATE_HL : COL_BTN_SLATE,
                          sel ? COL_TEXT : SDL_Color{71, 85, 105, 220},
                          sel ? 2 : 1);
        const std::string lbl = "Cancelar";
        const int tw = measure_text_w(font_md_, lbl);
        draw_text(font_md_, lbl, b.x + (b.w - tw) / 2, b.y + 13, COL_TEXT);
    }

    // Button 1 (right): Aplicar y Reiniciar
    {
        const auto& b = confirm_btns_[1];
        const bool sel = (ui.confirm_sel == 1);
        const SDL_Color fill = to_overture ? COL_OVERTURE : COL_ROSE_BTN;
        const SDL_Color fg   = to_overture ? COL_TEXT_DARK : COL_TEXT;
        const SDL_Color brd  = sel ? COL_TEXT : fill;
        draw_rounded_rect(b.x, b.y, b.w, b.h, 12, fill, brd, sel ? 3 : 1);
        const std::string lbl = "Aplicar y Reiniciar";
        const int tw = measure_text_w(font_md_, lbl);
        draw_text(font_md_, lbl, b.x + (b.w - tw) / 2, b.y + 13, fg);
    }
}

// =========================================================================
// 3. FULLSCREEN SETTINGS VIEW (COMPLETELY OVER THE SWITCH)
// =========================================================================
void Gui::draw_settings_header(const Config& cfg, const SystemStatus& st) {
    SDL_SetRenderDrawColor(ren_, COL_HEADER.r, COL_HEADER.g, COL_HEADER.b, 255);
    SDL_Rect hdr{0, 0, SCREEN_W, 88};
    SDL_RenderFillRect(ren_, &hdr);

    SDL_SetRenderDrawColor(ren_, COL_DIVIDER.r, COL_DIVIDER.g, COL_DIVIDER.b, 255);
    SDL_RenderDrawLine(ren_, 0, 88, SCREEN_W, 88);

    draw_emblem(66, 44);
    draw_text(font_xl_, "OvertureNX", 104, 18, COL_TEXT);

    char sub[128];
    snprintf(sub, sizeof(sub), "v%s  |  FW %u.%u.%u  |  %s  |  %s",
             APP_VERSION, st.fw_major, st.fw_minor, st.fw_micro,
             st.ams_version_str.c_str(), st.is_emummc ? "emuMMC" : "sysMMC");
    draw_text(font_sm_, sub, 106, 54, COL_MUTED);

    // Right: Back button ("← Volver")
    draw_rounded_rect(settings_back_btn_.x, settings_back_btn_.y,
                      settings_back_btn_.w, settings_back_btn_.h,
                      12, COL_BTN_SLATE, SDL_Color{71, 85, 105, 220}, 1);
    const std::string back_lbl = "← Volver";
    const int bw = measure_text_w(font_md_, back_lbl);
    draw_text(font_md_, back_lbl,
              settings_back_btn_.x + (settings_back_btn_.w - bw) / 2,
              settings_back_btn_.y + 10, COL_TEXT);

    // Synchronized Status Badge Pill immediately left of "← Volver"
    std::string status_txt = st.active_mode
        ? ("RED PRIVADA ACTIVA  (" + (st.active_server_ip.empty() ? cfg.server_ip : st.active_server_ip) + ")")
        : "MODO OFFLINE SEGURO (Nintendo bloqueado)";
    SDL_Color bg = st.active_mode ? COL_CYAN_SOFT : COL_AMBER_SOFT;
    SDL_Color bd = st.active_mode ? COL_OVERTURE : COL_AMBER;
    SDL_Color fg = st.active_mode ? COL_OVERTURE_LT : COL_AMBER;

    int tw = measure_text_w(font_sm_, status_txt);
    int pw = tw + 44;
    int px = settings_back_btn_.x - 16 - pw;
    draw_rounded_rect(px, 23, pw, 42, 21, bg, bd, 2);
    fill_circle(px + 20, 44, 5, bd);
    draw_text(font_sm_, status_txt, px + 34, 34, fg);
}

void Gui::draw_settings_actions(const Config& cfg, const UIState& ui) {
    draw_text(font_sm_, "CONFIGURACIÓN Y HERRAMIENTAS", 46, 102, COL_MUTED);
    const std::string hint = "(toca una tarjeta o usa Joy-Con + A)";
    int hw = measure_text_w(font_sm_, hint);
    draw_text(font_sm_, hint, 42 + 718 - hw, 102, COL_DIM);

    struct CardDef {
        std::string title;
        std::string subtitle;
        std::string badge;
        SDL_Color accent;
        SDL_Color badge_bg;
        SDL_Color badge_fg;
    };

    // ONLY these 3 actions in Settings (Activate/Offline are controlled exclusively by the main liquid switch)
    CardDef items[3] = {
        {
            "Cambiar IP del Servidor",
            "Edita server_ip con teclado en pantalla y guarda config.json",
            cfg.server_ddns.empty() ? cfg.server_ip : cfg.server_ddns,
            COL_OVERTURE,
            COL_CYAN_SOFT,
            COL_OVERTURE_LT
        },
        {
            "Probar Conexión con el Servidor",
            "Comprueba puertos :80 y :443 en tu PC y resolución DNS actual",
            "DIAGNÓSTICO",
            COL_OVERTURE,
            COL_CYAN_SOFT,
            COL_OVERTURE_LT
        },
        {
            "Opciones Avanzadas y Logs",
            "Recargar dns.mitm sin reiniciar, aplicar sin reinicio y ver overture.log",
            "HERRAMIENTAS",
            COL_MUTED,
            COL_BTN_SLATE,
            COL_TEXT
        }
    };

    for (int i = 0; i < 3; ++i) {
        const auto& r = settings_cards_[i];
        bool sel = (ui.view == UIView::Settings && ui.settings_sel == i);
        SDL_Color fill = sel ? COL_CARD_SEL : COL_CARD;
        SDL_Color border = sel ? COL_OVERTURE : COL_BORDER;
        int bw = sel ? 2 : 1;

        draw_rounded_rect(r.x, r.y, r.w, r.h, 14, fill, border, bw);

        // Left colored accent bar
        draw_rounded_rect(r.x + 14, r.y + 20, 6, r.h - 40, 3, items[i].accent, items[i].accent, 0);

        draw_text(font_lg_, items[i].title, r.x + 34, r.y + 22, COL_TEXT);
        draw_text(font_sm_, items[i].subtitle, r.x + 34, r.y + 60, COL_MUTED);

        // Right-aligned pill badge
        int tw = measure_text_w(font_sm_, items[i].badge);
        int pw = tw + 24;
        int bx = r.x + r.w - pw - 18;
        int dummy = 0;
        draw_pill(bx, r.y + (r.h - 30) / 2, items[i].badge, items[i].badge_bg, items[i].accent, items[i].badge_fg, dummy);
    }
}

void Gui::draw_status_panel(const Config& cfg, const SystemStatus& st, const UIState& ui) {
    const int px = 788;
    const int pw = 450;

    draw_text(font_sm_, "ESTADO DEL SISTEMA", px + 4, 102, COL_MUTED);

    // Top system card (preserves all real-time fields)
    draw_rounded_rect(px, 132, pw, 304, 14, COL_SYS_CARD, COL_BORDER, 1);

    auto draw_row = [&](int y, const std::string& label, const std::string& val, SDL_Color val_col, bool divider) {
        draw_text(font_sm_, label, px + 20, y, COL_MUTED);
        int vw = measure_text_w(font_md_, val);
        draw_text(font_md_, val, px + pw - 20 - vw, y - 2, val_col);
        if (divider) {
            SDL_SetRenderDrawColor(ren_, COL_DIVIDER.r, COL_DIVIDER.g, COL_DIVIDER.b, 255);
            SDL_RenderDrawLine(ren_, px + 20, y + 30, px + pw - 20, y + 30);
        }
    };

    draw_row(152, "Servidor configurado", truncate_str(cfg.server_ip, 22), COL_OVERTURE_LT, true);
    draw_row(192, "IP de esta Switch", st.switch_ip, st.switch_ip == "Sin red" ? COL_AMBER : COL_TEXT, true);

    std::string exo_val = (st.blank_prodinfo_emummc == 0) ? "0 (Listo)" :
                          (st.blank_prodinfo_emummc == 1) ? "1 (Oculto)" : "No definido";
    draw_row(232, "/exosphere.ini", exo_val, st.blank_prodinfo_emummc == 0 ? COL_GREEN : COL_AMBER, true);

    draw_row(272, "PRODINFO en RAM",
             st.prodinfo_is_blank_in_ram ? "OCULTO (reinicia)" : "ACTIVO (listo)",
             st.prodinfo_is_blank_in_ram ? COL_AMBER : COL_GREEN, true);

    char patch_txt[128];
    snprintf(patch_txt, sizeof(patch_txt), "%d/%d SSL  |  %d/%d Web",
             st.ssl_patches_installed, st.ssl_patches_available,
             st.browser_patches_installed, st.browser_patches_available);
    draw_row(312, "Parches CA (.ips)", patch_txt,
             (st.ssl_patches_installed > 0) ? COL_OVERTURE_LT : COL_MUTED, true);

    std::string bid_txt = st.ssl_build_id.empty()
        ? "No detectado"
        : (st.ssl_build_id.substr(0, 10) + (st.ssl_patch_matched ? " [MATCH]" : " [SIN IPS]"));
    draw_row(352, "SSL Build ID", bid_txt,
             st.ssl_build_id.empty() ? COL_MUTED : (st.ssl_patch_matched ? COL_GREEN : COL_NINTENDO_LT), true);

    char dom_txt[128];
    snprintf(dom_txt, sizeof(dom_txt), "%zu redir  |  %zu juego  |  %zu bloq",
             cfg.redirect_domains.size(), cfg.game_domains.size(), cfg.block_domains.size());
    draw_text(font_sm_, "Reglas dns.mitm", px + 20, 392, COL_MUTED);
    int dw = measure_text_w(font_sm_, dom_txt);
    draw_text(font_sm_, dom_txt, px + pw - 20 - dw, 392, COL_TEXT);

    // Bottom Result / Last Status Card
    const int dy = 452;
    const int dh = 186;
    SDL_Color res_border = ui.toast_ok ? COL_BORDER : COL_NINTENDO;
    draw_rounded_rect(px, dy, pw, dh, 14, COL_SYS_CARD, res_border, ui.toast_ok ? 1 : 2);

    if (ui.has_net_res) {
        draw_text(font_md_, "Resultado de Prueba de Red", px + 20, dy + 14, COL_OVERTURE_LT);
        draw_text(font_sm_, std::string("HTTP  :80  -> ") + (ui.net_res.port80_ok ? "OK  " : "FALLO  ") + truncate_str(ui.net_res.port80_detail, 28),
                  px + 20, dy + 46, ui.net_res.port80_ok ? COL_GREEN : COL_NINTENDO_LT);
        draw_text(font_sm_, std::string("HTTPS :443 -> ") + (ui.net_res.port443_ok ? "OK  " : "FALLO  ") + truncate_str(ui.net_res.port443_detail, 28),
                  px + 20, dy + 72, ui.net_res.port443_ok ? COL_GREEN : COL_NINTENDO_LT);
        draw_text(font_sm_, "DNS accounts -> " + ui.net_res.dns_accounts_ip, px + 20, dy + 104, COL_TEXT);
        draw_text(font_sm_, "DNS baas     -> " + ui.net_res.dns_baas_ip, px + 20, dy + 128, COL_TEXT);
        draw_text(font_sm_, "DNS ctest    -> " + ui.net_res.dns_ctest_ip, px + 20, dy + 152, COL_TEXT);
    } else {
        draw_text(font_md_, "Último Estado", px + 20, dy + 16, ui.toast_ok ? COL_GREEN : COL_NINTENDO_LT);
        draw_text(font_md_, ui.toast_msg.empty() ? "Configuración cargada correctamente." : ui.toast_msg,
                  px + 20, dy + 50, COL_TEXT, pw - 40);
        if (!st.conflicting_hosts_warning.empty()) {
            draw_text(font_sm_, st.conflicting_hosts_warning, px + 20, dy + 124, COL_NINTENDO_LT, pw - 40);
        } else {
            draw_text(font_sm_, "Consejo: primero prueba [Probar Conexión] y luego activa la red.",
                      px + 20, dy + 132, COL_DIM, pw - 40);
        }
    }
}

void Gui::draw_settings_footer(const UIState& ui) {
    SDL_SetRenderDrawColor(ren_, COL_FOOTER.r, COL_FOOTER.g, COL_FOOTER.b, 255);
    SDL_Rect ftr{0, 656, SCREEN_W, 64};
    SDL_RenderFillRect(ren_, &ftr);

    SDL_SetRenderDrawColor(ren_, COL_DIVIDER.r, COL_DIVIDER.g, COL_DIVIDER.b, 255);
    SDL_RenderDrawLine(ren_, 0, 656, SCREEN_W, 656);

    const char* hints = (ui.view == UIView::Settings)
        ? "[Arriba/Abajo] Navegar    [A] Seleccionar    [X] Editar IP    [Y] Probar Red    [B] Volver"
        : "[Arriba/Abajo] Navegar    [A] Confirmar    [B] Cerrar    [Táctil] Tocar";
    draw_text(font_sm_, hints, 42, 678, COL_MUTED);

    draw_rounded_rect(settings_exit_btn_.x, settings_exit_btn_.y,
                      settings_exit_btn_.w, settings_exit_btn_.h,
                      10, COL_RED_SOFT, COL_NINTENDO, 1);
    int ew = measure_text_w(font_sm_, "[+] Salir");
    draw_text(font_sm_, "[+] Salir",
              settings_exit_btn_.x + (settings_exit_btn_.w - ew) / 2,
              settings_exit_btn_.y + 10, COL_TEXT);
}

void Gui::draw_settings_screen(const Config& cfg, const SystemStatus& st, const UIState& ui) {
    SDL_SetRenderDrawColor(ren_, COL_SETTINGS_BG.r, COL_SETTINGS_BG.g, COL_SETTINGS_BG.b, 255);
    SDL_RenderClear(ren_);

    draw_settings_header(cfg, st);
    draw_settings_actions(cfg, ui);
    draw_status_panel(cfg, st, ui);
    draw_settings_footer(ui);
}

// =========================================================================
// 4. ADVANCED OPTIONS & LOG VIEWER MODAL (OVER SETTINGS)
// =========================================================================
void Gui::draw_advanced_modal(const SystemStatus& st, const UIState& ui) {
    SDL_SetRenderDrawColor(ren_, 5, 8, 16, 195);
    SDL_Rect dim{0, 0, SCREEN_W, SCREEN_H};
    SDL_RenderFillRect(ren_, &dim);

    const auto& mr = adv_modal_rect_;
    draw_rounded_rect(mr.x, mr.y, mr.w, mr.h, 18, COL_MODAL_BG, COL_OVERTURE, 2);
    draw_text(font_xl_, "Opciones Avanzadas y Registro (overture.log)", 210, 108, COL_TEXT);

    std::string labels[4] = {
        std::string("Log debug de dns.mitm en system_settings.ini:  ") + (st.dns_debug_log_enabled ? "ACTIVADO (ON)" : "DESACTIVADO (OFF)"),
        "Recargar dns.mitm en caliente (IPC) y volcar startup.log",
        "Aplicar configuración SIN reiniciar (solo pruebas avanzadas)",
        "Cerrar y volver a Ajustes"
    };
    SDL_Color accents[4] = {COL_OVERTURE, COL_OVERTURE, COL_AMBER, COL_MUTED};

    for (int i = 0; i < 4; ++i) {
        bool sel = (ui.adv_sel == i);
        const auto& r = adv_cards_[i];
        draw_rounded_rect(r.x, r.y, r.w, r.h, 12, sel ? COL_CARD_SEL : COL_CARD,
                          sel ? accents[i] : COL_BORDER, sel ? 3 : 1);
        draw_text(font_md_, labels[i], r.x + 22, r.y + 21, COL_TEXT);
    }

    // Recent log viewer inside advanced modal
    draw_rounded_rect(210, 474, 860, 150, 12, COL_MAIN_BG, COL_DIVIDER, 1);
    draw_text(font_sm_, "Últimas líneas de sdmc:/switch/overture-nx/overture.log:", 226, 482, COL_OVERTURE_LT);
    auto recent = log_recent_lines(5);
    int ly = 506;
    for (const auto& l : recent) {
        draw_text(font_sm_, truncate_str(l, 96), 226, ly, COL_MUTED);
        ly += 22;
    }
}

void Gui::draw_busy_overlay(const std::string& msg, bool accent_overture) {
    SDL_SetRenderDrawColor(ren_, 5, 8, 16, 210);
    SDL_Rect dim{0, 0, SCREEN_W, SCREEN_H};
    SDL_RenderFillRect(ren_, &dim);

    SDL_Color accent = accent_overture ? COL_OVERTURE : COL_NINTENDO;
    draw_rounded_rect(340, 286, 600, 140, 18, COL_MODAL_BG, accent, 2);
    int tw = measure_text_w(font_lg_, msg);
    draw_text(font_lg_, msg, 340 + (600 - tw) / 2, 342, COL_TEXT);
}

// =========================================================================
// RENDER DISPATCH
// =========================================================================
void Gui::render(const Config& cfg, const SystemStatus& st, const UIState& ui) {
    if (ui.view == UIView::Settings || ui.view == UIView::Advanced) {
        draw_settings_screen(cfg, st, ui);
        if (ui.view == UIView::Advanced) {
            draw_advanced_modal(st, ui);
        }
    } else {
        draw_main_screen(st, ui);
        if (ui.view == UIView::ConfirmActivate) {
            draw_confirm_modal(ui, true);
        } else if (ui.view == UIView::ConfirmOffline) {
            draw_confirm_modal(ui, false);
        }
    }

    SDL_RenderPresent(ren_);
}

void Gui::render_busy(const Config& cfg, const SystemStatus& st, const UIState& ui, const std::string& busy_msg) {
    if (ui.view == UIView::Settings || ui.view == UIView::Advanced) {
        draw_settings_screen(cfg, st, ui);
    } else {
        draw_main_screen(st, ui);
    }
    bool accent_overture = (ui.view == UIView::ConfirmActivate || ui.view == UIView::Settings || ui.view == UIView::Advanced || !st.active_mode);
    draw_busy_overlay(busy_msg, accent_overture);
    SDL_RenderPresent(ren_);
}

// =========================================================================
// TOUCHSCREEN HIT-TESTING (1280x720)
// =========================================================================
UIAction Gui::handle_touch_tap(int tx, int ty, const SystemStatus& st, UIState& ui) {
    if (ui.view == UIView::Main) {
        if (ui.main_status_phase == MainStatusPhase::Error) {
            ui.main_status_phase = MainStatusPhase::Idle;
        }
        if (main_exit_btn_.contains(tx, ty)) {
            return UIAction::ExitApp;
        }
        if (settings_btn_rect_.contains(tx, ty)) {
            ui.main_focus = 0;
            ui.view = UIView::Settings;
            return UIAction::OpenSettings;
        }
        if (switch_rect_.contains(tx, ty)) {
            ui.main_focus = 0;
            ui.view = st.active_mode ? UIView::ConfirmOffline : UIView::ConfirmActivate;
            ui.confirm_sel = 1;
            return UIAction::None;
        }
        if (label_nintendo_rect_.contains(tx, ty)) {
            ui.main_focus = 0;
            if (st.active_mode) {
                ui.view = UIView::ConfirmOffline;
                ui.confirm_sel = 1;
            } else {
                trigger_slosh();
            }
            return UIAction::None;
        }
        if (label_overture_rect_.contains(tx, ty)) {
            ui.main_focus = 0;
            if (!st.active_mode) {
                ui.view = UIView::ConfirmActivate;
                ui.confirm_sel = 1;
            } else {
                trigger_slosh();
            }
            return UIAction::None;
        }
        return UIAction::None;
    }

    if (ui.view == UIView::ConfirmActivate || ui.view == UIView::ConfirmOffline) {
        if (confirm_btns_[0].contains(tx, ty)) {
            ui.confirm_sel = 0;
            ui.view = UIView::Main;
            return UIAction::CloseModal;
        }
        if (confirm_btns_[1].contains(tx, ty)) {
            ui.confirm_sel = 1;
            bool act = (ui.view == UIView::ConfirmActivate);
            ui.view = UIView::Main;
            return act ? UIAction::ActivateReboot : UIAction::OfflineReboot;
        }
        if (!confirm_card_rect_.contains(tx, ty)) {
            ui.view = UIView::Main;
            return UIAction::CloseModal;
        }
        return UIAction::None;
    }

    if (ui.view == UIView::Settings) {
        if (settings_exit_btn_.contains(tx, ty)) {
            return UIAction::ExitApp;
        }
        if (settings_back_btn_.contains(tx, ty)) {
            ui.view = UIView::Main;
            return UIAction::CloseSettings;
        }
        for (int i = 0; i < 3; ++i) {
            if (settings_cards_[i].contains(tx, ty)) {
                ui.settings_sel = i;
                switch (i) {
                    case 0: return UIAction::EditIP;
                    case 1: return UIAction::TestNetwork;
                    case 2: ui.view = UIView::Advanced; ui.adv_sel = 0; return UIAction::OpenAdvanced;
                }
            }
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
                    case 3: ui.view = UIView::Settings; return UIAction::CloseModal;
                }
            }
        }
        if (!adv_modal_rect_.contains(tx, ty)) {
            ui.view = UIView::Settings;
            return UIAction::CloseModal;
        }
    }

    return UIAction::None;
}

} // namespace overture
