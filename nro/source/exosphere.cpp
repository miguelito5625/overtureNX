#include "overture.hpp"

#include <cctype>
#include <cstdio>
#include <fstream>
#include <sstream>
#include <vector>

namespace overture {

namespace {

std::string trim(const std::string& s) {
    size_t start = 0;
    while (start < s.size() && std::isspace(static_cast<unsigned char>(s[start]))) start++;
    size_t end = s.size();
    while (end > start && std::isspace(static_cast<unsigned char>(s[end - 1]))) end--;
    return s.substr(start, end - start);
}

std::string to_lower(std::string s) {
    for (char& c : s) {
        c = static_cast<char>(std::tolower(static_cast<unsigned char>(c)));
    }
    return s;
}

std::string key_for_nand(const std::string& target_nand) {
    if (target_nand == "sysmmc") return "blank_prodinfo_sysmmc";
    return "blank_prodinfo_emummc";
}

OpResult update_ini_key(const std::string& path, const std::string& section_name,
                        const std::string& key_name, const std::string& value_str) {
    size_t slash = path.find_last_of('/');
    if (slash != std::string::npos && slash > 5) {
        ensure_dir_recursive(path.substr(0, slash));
    }

    std::vector<std::string> lines;
    {
        std::ifstream in(path);
        std::string line;
        while (std::getline(in, line)) {
            if (!line.empty() && line.back() == '\r') line.pop_back();
            lines.push_back(line);
        }
    }

    std::string target_sec_lower = "[" + to_lower(section_name) + "]";
    std::string target_key_lower = to_lower(key_name);

    bool in_section = false;
    bool section_found = false;
    bool key_updated = false;
    int last_line_of_section = -1;

    for (size_t i = 0; i < lines.size(); ++i) {
        std::string t = trim(lines[i]);
        if (t.empty() || t[0] == ';' || t[0] == '#') continue;

        if (t.front() == '[' && t.back() == ']') {
            if (in_section) {
                in_section = false;
            }
            if (to_lower(t) == target_sec_lower) {
                in_section = true;
                section_found = true;
                last_line_of_section = static_cast<int>(i);
            }
            continue;
        }

        if (in_section) {
            last_line_of_section = static_cast<int>(i);
            size_t eq = t.find('=');
            if (eq != std::string::npos) {
                std::string k = to_lower(trim(t.substr(0, eq)));
                if (k == target_key_lower) {
                    lines[i] = key_name + "=" + value_str;
                    key_updated = true;
                }
            }
        }
    }

    if (!key_updated) {
        if (section_found && last_line_of_section >= 0) {
            lines.insert(lines.begin() + last_line_of_section + 1, key_name + "=" + value_str);
        } else {
            if (!lines.empty() && !lines.back().empty()) {
                lines.push_back("");
            }
            lines.push_back("[" + section_name + "]");
            lines.push_back(key_name + "=" + value_str);
        }
    }

    std::string tmp = path + ".tmp";
    {
        std::ofstream out(tmp, std::ios::trunc);
        if (!out.is_open()) {
            log_error("No se pudo escribir %s", tmp.c_str());
            return {false, "No se pudo abrir " + path};
        }
        for (const auto& l : lines) {
            out << l << "\n";
        }
        out.flush();
        if (!out.good()) {
            return {false, "Error escribiendo " + path};
        }
    }

    remove(path.c_str());
    if (rename(tmp.c_str(), path.c_str()) != 0) {
        log_error("rename(%s -> %s) fallo", tmp.c_str(), path.c_str());
        return {false, "No se pudo guardar " + path};
    }

    log_info("INI actualizado: %s [%s] %s=%s", path.c_str(), section_name.c_str(), key_name.c_str(), value_str.c_str());
    return {true, "OK"};
}

bool read_ini_key(const std::string& path, const std::string& section_name,
                  const std::string& key_name, std::string& out_value) {
    std::ifstream in(path);
    if (!in.is_open()) return false;

    std::string target_sec_lower = "[" + to_lower(section_name) + "]";
    std::string target_key_lower = to_lower(key_name);
    bool in_section = false;
    std::string line;
    while (std::getline(in, line)) {
        std::string t = trim(line);
        if (t.empty() || t[0] == ';' || t[0] == '#') continue;
        if (t.front() == '[' && t.back() == ']') {
            in_section = (to_lower(t) == target_sec_lower);
            continue;
        }
        if (in_section) {
            size_t eq = t.find('=');
            if (eq != std::string::npos) {
                std::string k = to_lower(trim(t.substr(0, eq)));
                if (k == target_key_lower) {
                    out_value = trim(t.substr(eq + 1));
                    return true;
                }
            }
        }
    }
    return false;
}

} // namespace

int read_blank_prodinfo_value(const std::string& target_nand) {
    std::string val;
    if (!read_ini_key(EXOSPHERE_INI_PATH, "exosphere", key_for_nand(target_nand), val)) {
        return -1;
    }
    if (val == "0") return 0;
    if (val == "1") return 1;
    return -1;
}

OpResult set_blank_prodinfo_value(const std::string& target_nand, int value) {
    std::string key = key_for_nand(target_nand);
    // Eliminar archivo erroneo de v1.0.0 si existe en /atmosphere/config/exosphere.ini
    remove(LEGACY_WRONG_EXOSPHERE_INI_PATH);
    auto r = update_ini_key(EXOSPHERE_INI_PATH, "exosphere", key, value ? "1" : "0");
    if (!r.ok) return r;
    return {true, "sdmc:/exosphere.ini: " + key + "=" + (value ? "1" : "0")};
}

bool read_dns_debug_log_setting() {
    std::string val;
    if (!read_ini_key(SYSTEM_SETTINGS_INI_PATH, "atmosphere", "enable_dns_mitm_debug_log", val)) {
        return false;
    }
    std::string low = to_lower(val);
    return (low.find("0x1") != std::string::npos || low == "u8!1" || low == "1");
}

OpResult set_dns_debug_log_setting(bool enabled) {
    auto r = update_ini_key(SYSTEM_SETTINGS_INI_PATH, "atmosphere",
                            "enable_dns_mitm_debug_log", enabled ? "u8!0x1" : "u8!0x0");
    if (!r.ok) return r;
    return {true, std::string("dns_mitm debug log: ") + (enabled ? "HABILITADO" : "DESHABILITADO")};
}

} // namespace overture
