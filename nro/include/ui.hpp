#pragma once

#include "overture.hpp"
#include <SDL2/SDL.h>
#include <SDL2/SDL_ttf.h>
#include <cstdint>
#include <string>
#include <vector>

namespace overture {

enum class UIView {
    Main,
    ConfirmActivate,
    ConfirmOffline,
    Settings,
    Advanced,
};

enum class UIAction {
    None,
    ActivateReboot,
    OfflineReboot,
    EditIP,
    TestNetwork,
    OpenSettings,
    CloseSettings,
    OpenAdvanced,
    ToggleDnsDebugLog,
    ReloadDnsLive,
    ApplyNoReboot,
    CloseModal,
    ExitApp,
};

struct UIRect {
    int x = 0, y = 0, w = 0, h = 0;
    bool contains(int px, int py) const {
        return px >= x && px < x + w && py >= y && py < y + h;
    }
};

enum class MainStatusPhase {
    Idle,
    Working,
    Switching,
    Countdown,
    Error,
};

struct UIState {
    UIView view = UIView::Main;
    int main_focus = 0;     // 0=Liquid Switch, 1=Ajustes button
    int settings_sel = 0;   // 0=EditIP, 1=TestNetwork, 2=Advanced
    int adv_sel = 0;        // 0..3
    int confirm_sel = 1;    // 0=Cancelar (izq), 1=Aplicar y Reiniciar (der)

    // Inline status shown directly below the main liquid switch (no floating modal)
    MainStatusPhase main_status_phase = MainStatusPhase::Idle;
    bool main_status_target_overture = false;
    std::string main_status_title;
    std::string main_status_sub;
    float main_status_progress = 0.0f; // 0..1 (fill during Working/Switching, drain during Countdown)
    int main_countdown_sec = 0;        // 3, 2, 1, 0

    std::string toast_msg;
    bool toast_ok = true;
    bool has_net_res = false;
    NetTestResult net_res{};
    std::string busy_text;
};

class Gui {
public:
    Gui() = default;
    ~Gui();

    bool init();
    void shutdown();

    bool is_vsync_enabled() const { return vsync_enabled_; }

    // Synchronize switch visual animation state immediately (e.g. on startup)
    void sync_mode_immediate(bool active_mode);
    // Trigger subtle liquid slosh wave feedback (e.g. when tapping already-active side)
    void trigger_slosh();
    // Advance liquid wave / bubble / glow / thumb animations
    void update_animation(float dt_sec, bool active_mode);

    void render(const Config& cfg, const SystemStatus& st, const UIState& ui);
    void render_busy(const Config& cfg, const SystemStatus& st, const UIState& ui, const std::string& busy_msg);

    // Hit-test touchscreen tap (1280x720 coordinates) -> returns UIAction and updates selection/view
    UIAction handle_touch_tap(int tx, int ty, const SystemStatus& st, UIState& ui);

private:
    struct CachedTex {
        SDL_Texture* tex = nullptr;
        int w = 0;
        int h = 0;
    };

    SDL_Window* win_ = nullptr;
    SDL_Renderer* ren_ = nullptr;
    TTF_Font* font_xxl_ = nullptr;
    TTF_Font* font_xl_ = nullptr;
    TTF_Font* font_lg_ = nullptr;
    TTF_Font* font_md_ = nullptr;
    TTF_Font* font_sm_ = nullptr;
    bool pl_inited_ = false;
    bool ttf_inited_ = false;
    bool sdl_inited_ = false;
    bool vsync_enabled_ = false;

    // GPU textures for smooth 60 FPS animated main screen
    SDL_Texture* glow_tex_ = nullptr;
    SDL_Texture* switch_tex_ = nullptr;
    std::vector<uint32_t> switch_pixels_;

    CachedTex tex_label_nintendo_{};
    CachedTex tex_label_overture_{};
    CachedTex tex_btn_settings_{};
    CachedTex tex_btn_exit_{};
    CachedTex tex_main_hints_{};

    // Cached dynamic inline status textures below the main switch (rebuilt only on text/color change)
    CachedTex tex_inline_title_{};
    std::string inline_title_key_;
    CachedTex tex_inline_sub_{};
    std::string inline_sub_key_;

    // Liquid switch animation state
    float anim_mode_t_ = 0.0f;     // 0.0 = Nintendo (red), 1.0 = OvertureNX (cyan)
    float anim_thumb_t_ = 0.0f;    // Smooth spring-like thumb travel [0..1]
    float anim_time_ = 0.0f;       // Running clock for waves & bubbles
    float anim_slosh_ = 0.0f;      // Decaying wave surge [0..1]
    bool last_active_mode_ = false;

    // Interactive regions updated on layout
    UIRect switch_rect_{};
    UIRect label_nintendo_rect_{};
    UIRect label_overture_rect_{};
    UIRect settings_btn_rect_{};
    UIRect main_exit_btn_{};

    UIRect confirm_card_rect_{};
    UIRect confirm_btns_[2]{};     // 0=Cancelar, 1=Aplicar y Reiniciar

    UIRect settings_back_btn_{};
    UIRect settings_cards_[3]{};   // 0=IP, 1=Test, 2=Advanced
    UIRect settings_exit_btn_{};

    UIRect adv_modal_rect_{};
    UIRect adv_cards_[4]{};

    void compute_layout();
    void init_cached_textures();
    void destroy_cached_tex(CachedTex& ct);
    CachedTex make_text_tex(TTF_Font* font, const std::string& text, SDL_Color col);

    void draw_rounded_rect(int x, int y, int w, int h, int r, SDL_Color fill, SDL_Color border, int border_w = 1);
    void fill_circle(int cx, int cy, int r, SDL_Color col);
    void draw_gear_icon(int cx, int cy, SDL_Color col, SDL_Color bg_col);
    void draw_warning_icon(int cx, int cy, SDL_Color col);
    void draw_text(TTF_Font* font, const std::string& text, int x, int y, SDL_Color col, int max_w = 0);
    int measure_text_w(TTF_Font* font, const std::string& text);
    void draw_pill(int x, int y, const std::string& text, SDL_Color bg, SDL_Color border, SDL_Color fg, int& out_w);
    void draw_emblem(int cx, int cy);

    void update_liquid_switch_texture();
    void draw_main_screen(const SystemStatus& st, const UIState& ui);
    void draw_main_inline_status(const UIState& ui);

    void draw_settings_screen(const Config& cfg, const SystemStatus& st, const UIState& ui);
    void draw_settings_header(const Config& cfg, const SystemStatus& st);
    void draw_settings_actions(const Config& cfg, const UIState& ui);
    void draw_status_panel(const Config& cfg, const SystemStatus& st, const UIState& ui);
    void draw_settings_footer(const UIState& ui);

    void draw_confirm_modal(const UIState& ui, bool to_overture);
    void draw_advanced_modal(const SystemStatus& st, const UIState& ui);
    void draw_busy_overlay(const std::string& msg, bool accent_overture);
};

} // namespace overture
