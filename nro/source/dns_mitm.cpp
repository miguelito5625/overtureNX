#include "overture.hpp"

#include <switch.h>
#include <arpa/inet.h>
#include <netdb.h>
#include <sys/socket.h>
#include <dirent.h>
#include <sys/stat.h>
#include <cerrno>
#include <cstring>
#include <fstream>
#include <sstream>

namespace overture {

namespace {

bool file_exists(const std::string& path) {
    struct stat st{};
    return stat(path.c_str(), &st) == 0;
}

bool copy_text_file(const std::string& src, const std::string& dst) {
    std::ifstream in(src, std::ios::binary);
    if (!in.is_open()) return false;
    std::ofstream out(dst, std::ios::binary | std::ios::trunc);
    if (!out.is_open()) return false;
    out << in.rdbuf();
    out.flush();
    return out.good();
}

std::string backup_path_for(const std::string& hosts_path) {
    size_t slash = hosts_path.find_last_of('/');
    if (slash == std::string::npos) return "backup_" + hosts_path;
    return hosts_path.substr(0, slash + 1) + "backup_" + hosts_path.substr(slash + 1);
}

} // namespace

std::string get_target_hosts_path(const Config& cfg, bool is_emummc) {
    if (cfg.target_nand == "sysmmc") {
        return std::string(HOSTS_DIR) + "/sysmmc.txt";
    }
    if (cfg.target_nand == "default") {
        return std::string(HOSTS_DIR) + "/default.txt";
    }
    if (!is_emummc) {
        log_warn("target_nand='emummc' pero la consola parece estar en sysMMC. Se usara emummc.txt segun config.json.");
    }
    return std::string(HOSTS_DIR) + "/emummc.txt";
}

std::string check_conflicting_hosts_files(const std::string& target_path) {
    DIR* d = opendir(HOSTS_DIR);
    if (!d) return "";
    std::string warn;
    while (struct dirent* ent = readdir(d)) {
        std::string n(ent->d_name);
        // Atmosphere prioritizes emummc_%04lx.txt over emummc.txt!
        if (n.rfind("emummc_", 0) == 0 && n.size() > 11 && n.substr(n.size() - 4) == ".txt") {
            std::string full = std::string(HOSTS_DIR) + "/" + n;
            if (full != target_path) {
                warn = "AVISO: Existe " + n + " que tiene prioridad sobre emummc.txt!";
                log_warn("%s", warn.c_str());
                break;
            }
        }
    }
    closedir(d);
    return warn;
}

bool detect_hosts_active_state(const std::string& hosts_path, std::string& out_ip) {
    out_ip.clear();
    std::ifstream in(hosts_path);
    if (!in.is_open()) return false;
    std::string line;
    bool found_active = false;
    while (std::getline(in, line)) {
        if (line.find("# OVERTURE_STATE=ACTIVE") != std::string::npos) {
            found_active = true;
        }
        const std::string prefix = "# OVERTURE_SERVER_IP=";
        size_t pos = line.find(prefix);
        if (pos != std::string::npos) {
            out_ip = line.substr(pos + prefix.size());
            while (!out_ip.empty() && (out_ip.back() == '\r' || out_ip.back() == '\n' || out_ip.back() == ' ')) {
                out_ip.pop_back();
            }
        }
    }
    return found_active;
}

OpResult resolve_server_ip(const Config& cfg, std::string& out_ip) {
    if (!cfg.server_ddns.empty()) {
        log_info("Resolviendo DDNS '%s'...", cfg.server_ddns.c_str());
        struct addrinfo hints{};
        hints.ai_family = AF_INET;
        hints.ai_socktype = SOCK_STREAM;
        struct addrinfo* res = nullptr;
        int rc = getaddrinfo(cfg.server_ddns.c_str(), nullptr, &hints, &res);
        if (rc != 0 || !res) {
            log_error("getaddrinfo('%s') fallo: rc=%d (%s)", cfg.server_ddns.c_str(), rc, gai_strerror(rc));
            return {false, "No se pudo resolver server_ddns: " + cfg.server_ddns};
        }
        char ipbuf[INET_ADDRSTRLEN] = {};
        auto* sin = reinterpret_cast<struct sockaddr_in*>(res->ai_addr);
        inet_ntop(AF_INET, &(sin->sin_addr), ipbuf, sizeof(ipbuf));
        freeaddrinfo(res);
        out_ip = ipbuf;
        if (!is_valid_ipv4(out_ip)) {
            log_error("DDNS devolvio IPv4 invalida: %s", out_ip.c_str());
            return {false, "DDNS devolvio IP invalida: " + out_ip};
        }
        log_info("DDNS '%s' resuelto a %s", cfg.server_ddns.c_str(), out_ip.c_str());
        return {true, "DDNS resuelto a " + out_ip};
    }

    if (!is_valid_ipv4(cfg.server_ip)) {
        log_error("server_ip invalida en config.json: '%s'", cfg.server_ip.c_str());
        return {false, "server_ip invalida: " + cfg.server_ip};
    }
    out_ip = cfg.server_ip;
    return {true, "IP valida: " + out_ip};
}

OpResult write_hosts_active(const std::string& hosts_path, const Config& cfg, const std::string& resolved_ip) {
    if (!is_valid_ipv4(resolved_ip)) {
        return {false, "IPv4 invalida: " + resolved_ip};
    }
    if (!ensure_dir_recursive(HOSTS_DIR)) {
        return {false, "No se pudo crear /atmosphere/hosts"};
    }

    // One-time backup of user's original hosts file
    std::string bkp = backup_path_for(hosts_path);
    if (file_exists(hosts_path) && !file_exists(bkp)) {
        if (copy_text_file(hosts_path, bkp)) {
            log_info("Respaldo inicial creado: %s", bkp.c_str());
        } else {
            log_warn("No se pudo crear respaldo en %s", bkp.c_str());
        }
    }

    std::ostringstream ss;
    ss << "# OvertureNX - Archivo generado automaticamente por overture-nx.nro\n";
    ss << "# OVERTURE_STATE=ACTIVE\n";
    ss << "# OVERTURE_SERVER_IP=" << resolved_ip << "\n";
    ss << "# IMPORTANTE (Atmosphere dns_mitm): AddRedirection inserta al inicio, por lo que\n";
    ss << "# la ULTIMA regla coincidente en este archivo GANA.\n";
    ss << "# Por eso block_domains (127.0.0.1) va PRIMERO y redirect/game_domains AL FINAL.\n\n";

    ss << "# 1. Bloqueo catch-all hacia servidores oficiales de Nintendo (seguridad)\n";
    for (const auto& dom : cfg.block_domains) {
        ss << "127.0.0.1 " << dom << "\n";
    }
    ss << "\n# 2. Redirecciones de servicios del sistema hacia servidor privado (" << cfg.server_name << ")\n";
    for (const auto& dom : cfg.redirect_domains) {
        ss << resolved_ip << " " << dom << "\n";
    }
    ss << "\n# 3. Redirecciones especificas por juego (NEX)\n";
    for (const auto& dom : cfg.game_domains) {
        ss << resolved_ip << " " << dom << "\n";
    }

    std::string content = ss.str();
    // Atmosphere dns_mitm enforces hosts_size < 0x8000 (32768 bytes)
    if (content.size() >= 0x7F00) {
        log_error("Archivo hosts excede limite de Atmosphere (0x8000): %zu bytes", content.size());
        return {false, "Hosts demasiado grande (>32KB) para Atmosphere"};
    }

    std::string tmp_path = hosts_path + ".tmp";
    {
        std::ofstream out(tmp_path, std::ios::binary | std::ios::trunc);
        if (!out.is_open()) {
            log_error("No se pudo abrir %s (errno=%d)", tmp_path.c_str(), errno);
            return {false, "No se pudo abrir archivo temporal de hosts"};
        }
        out.write(content.data(), static_cast<std::streamsize>(content.size()));
        out.flush();
        if (!out.good()) {
            log_error("Error escribiendo %s", tmp_path.c_str());
            return {false, "Error de escritura en hosts"};
        }
    }

    remove(hosts_path.c_str());
    if (rename(tmp_path.c_str(), hosts_path.c_str()) != 0) {
        log_error("rename(%s -> %s) fallo: errno=%d", tmp_path.c_str(), hosts_path.c_str(), errno);
        return {false, "No se pudo mover archivo hosts definitivo"};
    }

    // Read-back verification (critical safety check before touching exosphere.ini!)
    std::ifstream verify(hosts_path, std::ios::binary);
    std::ostringstream vbuf;
    vbuf << verify.rdbuf();
    std::string vstr = vbuf.str();
    if (vstr.size() != content.size() ||
        vstr.find("127.0.0.1 *nintendo") == std::string::npos ||
        vstr.find("# OVERTURE_STATE=ACTIVE") == std::string::npos) {
        log_error("Verificacion de lectura de %s fallo! leido=%zu esperado=%zu",
                  hosts_path.c_str(), vstr.size(), content.size());
        return {false, "Fallo la verificacion post-escritura de hosts"};
    }

    log_info("Hosts ACTIVO escrito y verificado en %s (%zu bytes, %zu block, %zu redirect, %zu game -> %s)",
             hosts_path.c_str(), content.size(),
             cfg.block_domains.size(), cfg.redirect_domains.size(), cfg.game_domains.size(),
             resolved_ip.c_str());
    return {true, "Hosts ACTIVO aplicado -> " + resolved_ip};
}

OpResult write_hosts_offline(const std::string& hosts_path, const Config& cfg) {
    if (!ensure_dir_recursive(HOSTS_DIR)) {
        return {false, "No se pudo crear /atmosphere/hosts"};
    }

    std::ostringstream ss;
    ss << "# OvertureNX - Modo OFFLINE seguro (bloqueo Nintendo intacto)\n";
    ss << "# OVERTURE_STATE=OFFLINE\n\n";
    for (const auto& dom : cfg.block_domains) {
        ss << "127.0.0.1 " << dom << "\n";
    }

    std::string content = ss.str();
    std::string tmp_path = hosts_path + ".tmp";
    {
        std::ofstream out(tmp_path, std::ios::binary | std::ios::trunc);
        if (!out.is_open()) {
            return {false, "No se pudo crear hosts offline"};
        }
        out.write(content.data(), static_cast<std::streamsize>(content.size()));
        out.flush();
        if (!out.good()) {
            return {false, "Error escribiendo hosts offline"};
        }
    }
    remove(hosts_path.c_str());
    if (rename(tmp_path.c_str(), hosts_path.c_str()) != 0) {
        return {false, "No se pudo reemplazar hosts offline"};
    }
    log_info("Hosts OFFLINE escrito en %s (%zu reglas 127.0.0.1)", hosts_path.c_str(), cfg.block_domains.size());
    return {true, "Hosts restaurado a modo OFFLINE seguro."};
}

OpResult reload_dns_mitm_live() {
    Service sfdns{};
    Result rc = smGetService(&sfdns, "sfdnsres");
    if (R_FAILED(rc)) {
        log_error("smGetService('sfdnsres') fallo: 0x%x", rc);
        return {false, "No se pudo conectar a sfdnsres"};
    }
    rc = serviceDispatch(&sfdns, 65000); // AtmosphereReloadHostsFile
    serviceClose(&sfdns);
    if (R_FAILED(rc)) {
        log_warn("AtmosphereReloadHostsFile (cmd 65000) devolvio 0x%x", rc);
        return {false, "Recarga IPC devolvio error (usa reinicio completo)"};
    }
    log_info("dns.mitm recargado en caliente via IPC sfdnsres cmd 65000.");
    return {true, "dns.mitm recargado en caliente (sin reiniciar)."};
}

std::vector<std::string> dump_dns_mitm_startup_log() {
    std::vector<std::string> lines;
    std::ifstream in(DNS_MITM_STARTUP_LOG);
    if (!in.is_open()) {
        log_warn("No se encontro %s", DNS_MITM_STARTUP_LOG);
        return lines;
    }
    log_info("--- Inicio volcado de %s ---", DNS_MITM_STARTUP_LOG);
    std::string line;
    int count = 0;
    while (std::getline(in, line)) {
        if (!line.empty() && line.back() == '\r') line.pop_back();
        log_info("  [dns_mitm] %s", line.c_str());
        if (count < 12) lines.push_back(line);
        count++;
    }
    log_info("--- Fin volcado dns_mitm_startup.log (%d lineas) ---", count);
    return lines;
}

} // namespace overture
