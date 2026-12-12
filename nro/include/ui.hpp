#pragma once

#include "overture.hpp"
#include <SDL2/SDL.h>
#include <SDL2/SDL_ttf.h>
#include <string>
#include <vector>

namespace overture {

enum class UIView {
    Main,
    ConfirmActivate,
    ConfirmOffline,
    Advanced,
};

enum class UIAction {
    None,
    ActivateReboot,
    OfflineReboot,
    EditIP,
    TestNetwork,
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

struct UIState {
    UIView view = UIView::Main;
    int main_sel = 0;       // 0..4
    int adv_sel = 0;        // 0..3
    int confirm_sel = 0;    // 0=Confirm, 1=Cancel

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

    void render(const Config& cfg, const SystemStatus& st, const UIState& ui);
    void render_busy(const Config& cfg, const SystemStatus& st, const UIState& ui, const std::string& busy_msg);

    // Hit-test touchscreen tap (1280x720 coordinates) -> returns UIAction and updates selection
    UIAction handle_touch_tap(int tx, int ty, UIState& ui);

private:
    SDL_Window* win_ = nullptr;
    SDL_Renderer* ren_ = nullptr;
    TTF_Font* font_xl_ = nullptr;
    TTF_Font* font_lg_ = nullptr;
    TTF_Font* font_md_ = nullptr;
    TTF_Font* font_sm_ = nullptr;
    bool pl_inited_ = false;
    bool ttf_inited_ = false;
    bool sdl_inited_ = false;

    // Interactive regions updated on layout
    UIRect main_cards_[5]{};
    UIRect adv_cards_[4]{};
    UIRect confirm_btns_[2]{};
    UIRect exit_btn_{};

    void compute_layout();
    void draw_rounded_rect(int x, int y, int w, int h, int r, SDL_Color fill, SDL_Color border, int border_w = 1);
    void fill_circle(int cx, int cy, int r, SDL_Color col);
    void draw_text(TTF_Font* font, const std::string& text, int x, int y, SDL_Color col, int max_w = 0);
    int measure_text_w(TTF_Font* font, const std::string& text);
    void draw_pill(int x, int y, const std::string& text, SDL_Color bg, SDL_Color border, SDL_Color fg, int& out_w);
    void draw_emblem(int cx, int cy);
    void draw_header(const Config& cfg, const SystemStatus& st);
    void draw_main_actions(const Config& cfg, const SystemStatus& st, const UIState& ui);
    void draw_status_panel(const Config& cfg, const SystemStatus& st, const UIState& ui);
    void draw_footer(const UIState& ui);
    void draw_confirm_modal(const UIState& ui, const std::string& title, const std::string& line1,
                            const std::string& line2, SDL_Color accent);
    void draw_advanced_modal(const SystemStatus& st, const UIState& ui);
    void draw_busy_overlay(const std::string& msg);
};

} // namespace overture
