#include "overture.hpp"
#include "nlohmann/json.hpp"

#include <algorithm>
#include <arpa/inet.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <cerrno>
#include <cstring>
#include <fstream>
#include <sstream>

using json = nlohmann::json;

namespace overture {

namespace {

void populate_default_domains(Config& cfg) {
    if (cfg.redirect_domains.empty()) {
        cfg.redirect_domains = {
            "accounts.nintendo.com",
            "api.accounts.nintendo.com",
            "cdn.accounts.nintendo.com",
            "c-lp1.accounts.nintendo.com",
            "dauth-lp1.ndas.srv.nintendo.net",
            "dcert-lp1.ndas.srv.nintendo.net",
            "aauth-lp1.ndas.srv.nintendo.net",
            "aauth.hac.lp1.ndas.srv.nintendo.net",
            "acert-lp1.ndas.srv.nintendo.net",
            "m-lp1.baas.nintendo.com",
            "e0d67c509fb203858ebcb2fe3f88c2aa.baas.nintendo.com",
            "cdn-image-e0d67c509fb203858ebcb2fe3f88c2aa.baas.nintendo.com",
            "dragons.hac.lp1.dragons.nintendo.net",
            "dragonst.hac.lp1.dragons.nintendo.net",
            "tigers.hac.lp1.dragons.nintendo.net",
            "pubkey.lp1.dragons.nintendo.net",
            "gw.hac.lp1.vermillion.srv.nintendo.net",
            "ecs-lp1.hac.shop.nintendo.net",
            "ias-lp1.hac.shop.nintendo.net",
            "hac.lp1.savanna.srv.nintendo.net",
            "api.ec.nintendo.com",
            "storage.lp1.scsi.srv.nintendo.net",
            "migration.lp1.scsi.srv.nintendo.net",
            "scsi-policy-lp1.cdn.nintendo.net",
            "ctest.cdn.nintendo.net",
            "ctest-dl-lp1.cdn.nintendo.net",
            "ctest-ul-lp1.cdn.nintendo.net",
            "api.hac.lp1.ctest.srv.nintendo.net",
            "*.bcat.srv.nintendo.net",
            "bcat-list-lp1.cdn.nintendo.net",
            "bcat-topics-lp1.cdn.nintendo.net",
            "bcat-data-lp1.cdn.nintendo.net",
            "*.penne.srv.nintendo.net",
            "service-status-lp1.cdn.nintendo.net",
            "bvc-hac-lp1.cdn.nintendo.net",
            "capi.lp1.op2.nintendo.net",
            "app.lp1.five.nintendo.net",
            "api-lp1.frs.srv.nintendo.net",
            "nncs1-lp1.n.n.srv.nintendo.net",
            "nncs2-lp1.n.n.srv.nintendo.net",
            "*.s.n.srv.nintendo.net",
            "*.r.n.srv.nintendo.net"
        };
    }
    if (cfg.game_domains.empty()) {
        cfg.game_domains = {
            "g2b309e01-lp1.s.n.srv.nintendo.net",
            "g2b309e01-lp1.r.n.srv.nintendo.net",
            "g23380901-lp1.s.n.srv.nintendo.net",
            "g23380901-lp1.r.n.srv.nintendo.net"
        };
    }
    if (cfg.block_domains.empty()) {
        cfg.block_domains = {
            "*nintendo.*",
            "*nintendoswitch.*",
            "*nintendo.net",
            "*nintendo.com",
            "*nintendo.jp",
            "*nintendowifi.net",
            "*nintendo-europe.com"
        };
    }

    // Ensure FW 20-23 account/delete-user domains are present even in pre-existing config.json files
    static const char* kRequiredRedirectDomains[] = {
        "gw.hac.lp1.vermillion.srv.nintendo.net",
        "ecs-lp1.hac.shop.nintendo.net",
        "ias-lp1.hac.shop.nintendo.net",
        "hac.lp1.savanna.srv.nintendo.net",
        "api.ec.nintendo.com",
        "storage.lp1.scsi.srv.nintendo.net",
        "migration.lp1.scsi.srv.nintendo.net",
        "scsi-policy-lp1.cdn.nintendo.net"
    };
    for (const char* dom : kRequiredRedirectDomains) {
        if (std::find(cfg.redirect_domains.begin(), cfg.redirect_domains.end(), dom) == cfg.redirect_domains.end()) {
            cfg.redirect_domains.emplace_back(dom);
        }
    }
}

} // namespace

std::string extract_base_dir(const char* argv0) {
    if (!argv0 || argv0[0] == '\0') {
        return "sdmc:/switch/overture-nx";
    }
    std::string s(argv0);
    // Normalize backslashes if any
    for (char& c : s) {
        if (c == '\\') c = '/';
    }
    size_t slash = s.find_last_of('/');
    if (slash == std::string::npos) {
        return "sdmc:/switch/overture-nx";
    }
    std::string dir = s.substr(0, slash);
    if (dir.rfind("sdmc:", 0) != 0) {
        if (!dir.empty() && dir[0] == '/') {
            dir = "sdmc:" + dir;
        } else {
            dir = "sdmc:/" + dir;
        }
    }
    return dir;
}

std::string join_path(const std::string& a, const std::string& b) {
    if (b.empty()) return a;
    if (b.rfind("sdmc:", 0) == 0 || b[0] == '/') return b;
    if (a.empty()) return b;
    if (a.back() == '/') return a + b;
    return a + "/" + b;
}

bool ensure_dir_recursive(const std::string& path) {
    if (path.empty()) return false;
    std::string cur;
    size_t start = 0;
    if (path.rfind("sdmc:/", 0) == 0) {
        cur = "sdmc:/";
        start = 6;
    } else if (path[0] == '/') {
        cur = "/";
        start = 1;
    }

    while (start < path.size()) {
        size_t pos = path.find('/', start);
        std::string part = (pos == std::string::npos) ? path.substr(start) : path.substr(start, pos - start);
        if (!part.empty()) {
            if (!cur.empty() && cur.back() != '/') cur += '/';
            cur += part;
            struct stat st{};
            if (stat(cur.c_str(), &st) != 0) {
                if (mkdir(cur.c_str(), 0777) != 0 && errno != EEXIST) {
                    log_error("mkdir(%s) fallo: errno=%d (%s)", cur.c_str(), errno, strerror(errno));
                    return false;
                }
            }
        }
        if (pos == std::string::npos) break;
        start = pos + 1;
    }
    return true;
}

bool is_valid_ipv4(const std::string& ip) {
    if (ip.empty() || ip.size() > 15) return false;
    int dots = 0;
    for (char c : ip) {
        if (c == '.') dots++;
        else if (c < '0' || c > '9') return false;
    }
    if (dots != 3) return false;
    struct in_addr addr{};
    if (inet_pton(AF_INET, ip.c_str(), &addr) != 1) return false;
    uint32_t host = ntohl(addr.s_addr);
    if (host == 0 || host == 0xFFFFFFFFu) return false;
    return true;
}

OpResult load_config(const std::string& base_dir, Config& cfg) {
    std::string path = join_path(base_dir, "config.json");
    std::ifstream in(path);
    if (!in.is_open()) {
        log_warn("No se encontro %s; creando configuracion por defecto.", path.c_str());
        populate_default_domains(cfg);
        auto sr = save_config(base_dir, cfg);
        if (!sr.ok) {
            return {false, "No existe config.json y fallo al crearla: " + sr.message};
        }
        return {true, "config.json creada por defecto. Edita server_ip con [X]."};
    }

    try {
        json j;
        in >> j;
        cfg.server_name = j.value("server_name", cfg.server_name);
        cfg.server_ip = j.value("server_ip", cfg.server_ip);
        cfg.server_ddns = j.value("server_ddns", cfg.server_ddns);
        cfg.server_http_port = j.value("server_http_port", 80);
        cfg.server_https_port = j.value("server_https_port", 443);
        cfg.target_nand = j.value("target_nand", std::string("emummc"));
        cfg.manage_exosphere = j.value("manage_exosphere", true);
        cfg.enable_dns_mitm_debug_log = j.value("enable_dns_mitm_debug_log", true);
        cfg.ssl_patches_dir = j.value("ssl_patches_dir", std::string("patches/ssl"));
        cfg.browser_patches_dir = j.value("browser_patches_dir", std::string("patches/browser"));

        cfg.redirect_domains.clear();
        if (j.contains("redirect_domains") && j["redirect_domains"].is_array()) {
            for (const auto& item : j["redirect_domains"]) {
                if (item.is_string() && !item.get<std::string>().empty()) {
                    cfg.redirect_domains.push_back(item.get<std::string>());
                }
            }
        }
        cfg.game_domains.clear();
        if (j.contains("game_domains") && j["game_domains"].is_array()) {
            for (const auto& item : j["game_domains"]) {
                if (item.is_string() && !item.get<std::string>().empty()) {
                    cfg.game_domains.push_back(item.get<std::string>());
                }
            }
        }
        cfg.block_domains.clear();
        if (j.contains("block_domains") && j["block_domains"].is_array()) {
            for (const auto& item : j["block_domains"]) {
                if (item.is_string() && !item.get<std::string>().empty()) {
                    cfg.block_domains.push_back(item.get<std::string>());
                }
            }
        }
        populate_default_domains(cfg);

        log_info("config.json cargada: server_name='%s', ip='%s', ddns='%s', nand='%s', redirect=%zu, game=%zu, block=%zu",
                 cfg.server_name.c_str(), cfg.server_ip.c_str(), cfg.server_ddns.c_str(),
                 cfg.target_nand.c_str(), cfg.redirect_domains.size(), cfg.game_domains.size(),
                 cfg.block_domains.size());
        return {true, "Configuracion cargada correctamente."};
    } catch (const std::exception& e) {
        log_error("Error parseando %s: %s", path.c_str(), e.what());
        return {false, std::string("Error JSON en config.json: ") + e.what()};
    }
}

OpResult save_config(const std::string& base_dir, const Config& cfg) {
    ensure_dir_recursive(base_dir);
    std::string path = join_path(base_dir, "config.json");
    std::string tmp_path = path + ".tmp";

    json j;
    j["server_name"] = cfg.server_name;
    j["server_ip"] = cfg.server_ip;
    j["server_ddns"] = cfg.server_ddns;
    j["server_http_port"] = cfg.server_http_port;
    j["server_https_port"] = cfg.server_https_port;
    j["target_nand"] = cfg.target_nand;
    j["manage_exosphere"] = cfg.manage_exosphere;
    j["enable_dns_mitm_debug_log"] = cfg.enable_dns_mitm_debug_log;
    j["ssl_patches_dir"] = cfg.ssl_patches_dir;
    j["browser_patches_dir"] = cfg.browser_patches_dir;
    j["redirect_domains"] = cfg.redirect_domains;
    j["game_domains"] = cfg.game_domains;
    j["block_domains"] = cfg.block_domains;

    std::ofstream out(tmp_path, std::ios::trunc);
    if (!out.is_open()) {
        log_error("No se pudo abrir %s para escribir.", tmp_path.c_str());
        return {false, "No se pudo escribir config.json.tmp"};
    }
    out << j.dump(2) << "\n";
    out.flush();
    bool good = out.good();
    out.close();
    if (!good) {
        return {false, "Error de I/O al guardar config.json"};
    }

    remove(path.c_str());
    if (rename(tmp_path.c_str(), path.c_str()) != 0) {
        log_error("rename(%s -> %s) fallo: errno=%d", tmp_path.c_str(), path.c_str(), errno);
        return {false, "No se pudo reemplazar config.json"};
    }
    log_info("config.json guardada correctamente (server_ip=%s).", cfg.server_ip.c_str());
    return {true, "config.json guardada."};
}

} // namespace overture
