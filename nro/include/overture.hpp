#pragma once

#include <string>
#include <vector>
#include <cstdint>

namespace overture {

constexpr const char* APP_VERSION = "1.2.1";
constexpr const char* APP_TITLE = "OvertureNX";
constexpr const char* APP_AUTHOR = "OvertureNX";

constexpr const char* HOSTS_DIR = "sdmc:/atmosphere/hosts";
// Atmosphere lee exosphere.ini desde la RAIZ de la microSD (sdmc:/exosphere.ini)
constexpr const char* EXOSPHERE_INI_PATH = "sdmc:/exosphere.ini";
constexpr const char* LEGACY_WRONG_EXOSPHERE_INI_PATH = "sdmc:/atmosphere/config/exosphere.ini";
constexpr const char* SYSTEM_SETTINGS_INI_PATH = "sdmc:/atmosphere/config/system_settings.ini";
constexpr const char* ATMOSPHERE_CONFIG_DIR = "sdmc:/atmosphere/config";
constexpr const char* SSL_PATCH_DEST_DIR = "sdmc:/atmosphere/exefs_patches/overture_ssl";
constexpr const char* BROWSER_PATCH_DEST_DIR = "sdmc:/atmosphere/nro_patches/overture_browser";
constexpr const char* DNS_MITM_STARTUP_LOG = "sdmc:/atmosphere/logs/dns_mitm_startup.log";
constexpr const char* DNS_MITM_DEBUG_LOG = "sdmc:/atmosphere/logs/dns_mitm_debug.log";

struct Config {
    std::string server_name = "OvertureNX - Red Privada";
    std::string server_ip = "192.168.1.100";
    std::string server_ddns = "";
    int server_http_port = 80;
    int server_https_port = 443;
    std::string target_nand = "emummc"; // "emummc" | "sysmmc" | "default"
    bool manage_exosphere = true;
    bool enable_dns_mitm_debug_log = true;
    std::string ssl_patches_dir = "patches/ssl";
    std::string browser_patches_dir = "patches/browser";
    std::vector<std::string> redirect_domains;
    std::vector<std::string> game_domains;
    std::vector<std::string> block_domains;
};

struct SystemStatus {
    std::string base_dir;
    std::string config_path;
    std::string log_path;
    std::string firmware_str = "Desconocido";
    uint8_t fw_major = 0;
    uint8_t fw_minor = 0;
    uint8_t fw_micro = 0;
    std::string ams_version_str = "Desconocido";
    bool is_emummc = false;
    bool spl_ok = false;
    std::string switch_ip = "Sin red";

    std::string hosts_path;
    std::string conflicting_hosts_warning;
    bool active_mode = false;
    std::string active_server_ip;

    int blank_prodinfo_emummc = -1; // -1 unknown/not set, 0 false, 1 true
    bool prodinfo_is_blank_in_ram = true;
    bool dns_debug_log_enabled = false;

    std::string ssl_build_id;
    bool ssl_patch_matched = false;

    int ssl_patches_available = 0;
    int ssl_patches_installed = 0;
    int browser_patches_available = 0;
    int browser_patches_installed = 0;
};

struct OpResult {
    bool ok = false;
    std::string message;
};

struct NetTestResult {
    bool wifi_connected = false;
    std::string switch_ip;
    std::string target_ip;
    bool port80_ok = false;
    std::string port80_detail;
    bool port443_ok = false;
    std::string port443_detail;
    std::string dns_accounts_ip;
    std::string dns_baas_ip;
    std::string dns_ctest_ip;
};

// logger.cpp
void log_init(const std::string& log_file_path);
void log_close();
void log_info(const char* fmt, ...);
void log_warn(const char* fmt, ...);
void log_error(const char* fmt, ...);
std::vector<std::string> log_recent_lines(size_t max_lines);

// config.cpp
std::string extract_base_dir(const char* argv0);
bool is_valid_ipv4(const std::string& ip);
OpResult load_config(const std::string& base_dir, Config& cfg);
OpResult save_config(const std::string& base_dir, const Config& cfg);
std::string join_path(const std::string& a, const std::string& b);
bool ensure_dir_recursive(const std::string& path);

// dns_mitm.cpp
std::string get_target_hosts_path(const Config& cfg, bool is_emummc);
std::string check_conflicting_hosts_files(const std::string& target_path);
bool detect_hosts_active_state(const std::string& hosts_path, std::string& out_ip);
OpResult resolve_server_ip(const Config& cfg, std::string& out_ip);
OpResult write_hosts_active(const std::string& hosts_path, const Config& cfg, const std::string& resolved_ip);
OpResult write_hosts_offline(const std::string& hosts_path, const Config& cfg);
OpResult reload_dns_mitm_live();
std::vector<std::string> dump_dns_mitm_startup_log();

// patches.cpp
int count_ips_files(const std::string& dir);
bool detect_running_ssl_build_id(std::string& out_hex40, std::string& out_hex64);
bool has_matching_ssl_patch(const std::string& dir, const std::string& hex40, const std::string& hex64);
OpResult install_all_patches(const std::string& base_dir, const Config& cfg, int& ssl_copied, int& browser_copied);
OpResult remove_all_patches(int& ssl_removed, int& browser_removed);

// browser_patcher.cpp
struct BrowserAutoPatchReport {
    int nros_found = 0;
    int nros_matched_existing = 0;
    int nros_autopatched = 0;
    std::string summary;
};
BrowserAutoPatchReport inspect_and_autopatch_browser_dll(const std::string& base_dir, const Config& cfg);

// exosphere.cpp
int read_blank_prodinfo_value(const std::string& target_nand);
OpResult set_blank_prodinfo_value(const std::string& target_nand, int value);
bool read_dns_debug_log_setting();
OpResult set_dns_debug_log_setting(bool enabled);

// net_test.cpp
std::string get_switch_ip_string();
NetTestResult run_network_diagnostics(const Config& cfg);

} // namespace overture
