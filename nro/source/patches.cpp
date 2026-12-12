#include "overture.hpp"

#include <switch.h>
#include <dirent.h>
#include <sys/stat.h>
#include <unistd.h>
#include <cerrno>
#include <cstdio>
#include <cstring>
#include <fstream>
#include <vector>

namespace overture {

namespace {

bool ends_with_ips(const std::string& name) {
    if (name.size() < 4) return false;
    std::string ext = name.substr(name.size() - 4);
    for (char& c : ext) {
        if (c >= 'A' && c <= 'Z') c = static_cast<char>(c - 'A' + 'a');
    }
    return ext == ".ips";
}

bool copy_file_binary(const std::string& src, const std::string& dst) {
    std::ifstream in(src, std::ios::binary);
    if (!in.is_open()) {
        log_error("No se pudo abrir origen: %s", src.c_str());
        return false;
    }
    std::ofstream out(dst, std::ios::binary | std::ios::trunc);
    if (!out.is_open()) {
        log_error("No se pudo crear destino: %s", dst.c_str());
        return false;
    }
    out << in.rdbuf();
    out.flush();
    return out.good() && !in.bad();
}

int clear_ips_dir(const std::string& dir) {
    DIR* d = opendir(dir.c_str());
    if (!d) return 0;
    int removed = 0;
    std::vector<std::string> names;
    while (struct dirent* ent = readdir(d)) {
        std::string n(ent->d_name);
        if (n == "." || n == "..") continue;
        if (ends_with_ips(n)) {
            names.push_back(n);
        }
    }
    closedir(d);

    for (const auto& n : names) {
        std::string full = join_path(dir, n);
        if (remove(full.c_str()) == 0) {
            removed++;
        } else {
            log_warn("No se pudo eliminar %s (errno=%d)", full.c_str(), errno);
        }
    }
    rmdir(dir.c_str());
    return removed;
}

OpResult sync_ips_dir(const std::string& src_dir, const std::string& dst_dir, const char* label, int& out_copied) {
    out_copied = 0;
    DIR* d = opendir(src_dir.c_str());
    if (!d) {
        log_warn("[%s] Carpeta origen no encontrada: %s", label, src_dir.c_str());
        return {false, std::string("Falta carpeta de parches: ") + src_dir};
    }

    std::vector<std::string> files;
    while (struct dirent* ent = readdir(d)) {
        std::string n(ent->d_name);
        if (n == "." || n == "..") continue;
        if (ends_with_ips(n)) {
            files.push_back(n);
        }
    }
    closedir(d);

    if (files.empty()) {
        log_warn("[%s] No hay archivos .ips en %s", label, src_dir.c_str());
        return {false, std::string("Sin parches .ips en ") + src_dir};
    }

    clear_ips_dir(dst_dir);
    if (!ensure_dir_recursive(dst_dir)) {
        return {false, std::string("No se pudo crear ") + dst_dir};
    }

    for (const auto& n : files) {
        std::string src = join_path(src_dir, n);
        std::string dst = join_path(dst_dir, n);
        if (!copy_file_binary(src, dst)) {
            return {false, std::string("Fallo copiando parche ") + n};
        }
        out_copied++;
    }
    log_info("[%s] Instalados %d parches .ips en %s", label, out_copied, dst_dir.c_str());
    return {true, "OK"};
}

} // namespace

int count_ips_files(const std::string& dir) {
    DIR* d = opendir(dir.c_str());
    if (!d) return 0;
    int count = 0;
    while (struct dirent* ent = readdir(d)) {
        std::string n(ent->d_name);
        if (n == "." || n == "..") continue;
        if (ends_with_ips(n)) count++;
    }
    closedir(d);
    return count;
}

bool detect_running_ssl_build_id(std::string& out_hex40, std::string& out_hex64) {
    out_hex40.clear();
    out_hex64.clear();

    Result rc_pm = pmdmntInitialize();
    Result rc_ldr = ldrDmntInitialize();
    if (R_FAILED(rc_pm) || R_FAILED(rc_ldr)) {
        log_warn("[SSL] No se pudo inicializar pmdmnt/ldr:dmnt (pm=0x%x ldr=0x%x)", rc_pm, rc_ldr);
        if (R_SUCCEEDED(rc_ldr)) ldrDmntExit();
        if (R_SUCCEEDED(rc_pm)) pmdmntExit();
        return false;
    }

    u64 ssl_pid = 0;
    Result rc = pmdmntGetProcessId(&ssl_pid, 0x0100000000000024ULL);
    bool found = false;
    if (R_SUCCEEDED(rc) && ssl_pid != 0) {
        LoaderModuleInfo mods[4]{};
        s32 num = 0;
        rc = ldrDmntGetProcessModuleInfo(ssl_pid, mods, 4, &num);
        if (R_SUCCEEDED(rc) && num > 0) {
            // Find the main NSO (usually index 0 or 1; log all non-zero build IDs)
            for (s32 i = 0; i < num; ++i) {
                char h64[65] = {};
                bool any_nz = false;
                for (int b = 0; b < 32; ++b) {
                    if (mods[i].build_id[b] != 0) any_nz = true;
                    snprintf(h64 + b * 2, 3, "%02X", mods[i].build_id[b]);
                }
                if (!any_nz) continue;
                std::string full64(h64);
                std::string short40 = full64.substr(0, 40);
                log_info("[SSL] Modulo[%d] base=0x%lx size=0x%lx build_id40=%s",
                         i, (unsigned long)mods[i].base_address, (unsigned long)mods[i].size, short40.c_str());
                // index 1 is usually 'main' (index 0 is rtld) if num >= 2
                if (!found || i == 1) {
                    out_hex40 = short40;
                    out_hex64 = full64;
                    found = true;
                }
            }
        } else {
            log_warn("[SSL] ldrDmntGetProcessModuleInfo fallo: rc=0x%x num=%d", rc, num);
        }
    } else {
        log_warn("[SSL] pmdmntGetProcessId(ssl 0100000000000024) fallo: rc=0x%x", rc);
    }

    ldrDmntExit();
    pmdmntExit();
    return found;
}

bool has_matching_ssl_patch(const std::string& dir, const std::string& hex40, const std::string& hex64) {
    if (hex40.empty()) return false;
    struct stat st{};
    std::string p40 = join_path(dir, hex40 + ".ips");
    if (stat(p40.c_str(), &st) == 0) return true;
    if (!hex64.empty()) {
        std::string p64 = join_path(dir, hex64 + ".ips");
        if (stat(p64.c_str(), &st) == 0) return true;
    }
    return false;
}

OpResult install_all_patches(const std::string& base_dir, const Config& cfg, int& ssl_copied, int& browser_copied) {
    ssl_copied = 0;
    browser_copied = 0;

    std::string ssl_src = join_path(base_dir, cfg.ssl_patches_dir);
    auto r1 = sync_ips_dir(ssl_src, SSL_PATCH_DEST_DIR, "SSL", ssl_copied);
    if (!r1.ok) {
        return r1;
    }

    std::string brw_src = join_path(base_dir, cfg.browser_patches_dir);
    auto r2 = sync_ips_dir(brw_src, BROWSER_PATCH_DEST_DIR, "Browser", browser_copied);
    if (!r2.ok) {
        log_warn("Parches de navegador no instalados (%s). El Web Applet puede rechazar TLS.", r2.message.c_str());
        return {true, "SSL OK (" + std::to_string(ssl_copied) + "), aviso Browser: " + r2.message};
    }

    return {true, "Parches instalados: " + std::to_string(ssl_copied) + " SSL + " + std::to_string(browser_copied) + " Browser."};
}

OpResult remove_all_patches(int& ssl_removed, int& browser_removed) {
    ssl_removed = clear_ips_dir(SSL_PATCH_DEST_DIR);
    browser_removed = clear_ips_dir(BROWSER_PATCH_DEST_DIR);
    log_info("Parches eliminados: %d SSL, %d Browser.", ssl_removed, browser_removed);
    return {true, "Parches eliminados (" + std::to_string(ssl_removed) + " SSL, " + std::to_string(browser_removed) + " Browser)."};
}

} // namespace overture
