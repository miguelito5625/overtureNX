#include "overture.hpp"

#include <switch.h>
#include <dirent.h>
#include <sys/stat.h>
#include <algorithm>
#include <cctype>
#include <cstdio>
#include <cstring>
#include <fstream>
#include <map>
#include <string>
#include <vector>

namespace overture {

namespace {

inline uint16_t rd_le16(const uint8_t* p) {
    return static_cast<uint16_t>(p[0]) | (static_cast<uint16_t>(p[1]) << 8);
}

inline uint32_t rd_le32(const uint8_t* p) {
    return static_cast<uint32_t>(p[0]) |
           (static_cast<uint32_t>(p[1]) << 8) |
           (static_cast<uint32_t>(p[2]) << 16) |
           (static_cast<uint32_t>(p[3]) << 24);
}

inline uint32_t rd_be32(const uint8_t* p) {
    return (static_cast<uint32_t>(p[0]) << 24) |
           (static_cast<uint32_t>(p[1]) << 16) |
           (static_cast<uint32_t>(p[2]) << 8) |
           static_cast<uint32_t>(p[3]);
}

inline void wr_be32(std::vector<uint8_t>& out, uint32_t v) {
    out.push_back(static_cast<uint8_t>((v >> 24) & 0xFF));
    out.push_back(static_cast<uint8_t>((v >> 16) & 0xFF));
    out.push_back(static_cast<uint8_t>((v >> 8) & 0xFF));
    out.push_back(static_cast<uint8_t>(v & 0xFF));
}

inline void wr_be16(std::vector<uint8_t>& out, uint16_t v) {
    out.push_back(static_cast<uint8_t>((v >> 8) & 0xFF));
    out.push_back(static_cast<uint8_t>(v & 0xFF));
}

// Raw LZ4 block decompressor that appends into dst (supports dependent block history!).
bool lz4_decompress_block_append(const uint8_t* src, size_t src_size, std::vector<uint8_t>& dst, size_t max_out) {
    size_t ip = 0;
    while (ip < src_size) {
        uint8_t token = src[ip++];
        size_t lit_len = token >> 4;
        if (lit_len == 15) {
            uint8_t s = 0;
            do {
                if (ip >= src_size) return false;
                s = src[ip++];
                lit_len += s;
            } while (s == 255);
        }
        if (ip + lit_len > src_size || dst.size() + lit_len > max_out) return false;
        if (lit_len > 0) {
            size_t old_sz = dst.size();
            dst.resize(old_sz + lit_len);
            std::memcpy(dst.data() + old_sz, src + ip, lit_len);
            ip += lit_len;
        }
        if (ip >= src_size) break;

        if (ip + 2 > src_size) return false;
        uint16_t offset = rd_le16(src + ip);
        ip += 2;
        if (offset == 0 || offset > dst.size()) return false;

        size_t match_len = (token & 0x0F) + 4;
        if ((token & 0x0F) == 15) {
            uint8_t s = 0;
            do {
                if (ip >= src_size) return false;
                s = src[ip++];
                match_len += s;
            } while (s == 255);
        }
        if (dst.size() + match_len > max_out) return false;

        size_t match_pos = dst.size() - offset;
        size_t old_sz = dst.size();
        dst.resize(old_sz + match_len);
        uint8_t* p = dst.data();
        for (size_t k = 0; k < match_len; ++k) {
            p[old_sz + k] = p[match_pos + k];
        }
    }
    return true;
}

// Standard LZ4 Frame (magic 0x184D2204)
bool lz4_decompress_frame(const uint8_t* src, size_t src_size, std::vector<uint8_t>& out, size_t max_out) {
    if (src_size < 7) return false;
    if (rd_le32(src) != 0x184D2204U) return false;

    uint8_t flg = src[4];
    // Version bits (7..6) must be 01
    if ((flg & 0xC0) != 0x40) return false;
    bool has_block_checksum = (flg & 0x10) != 0;
    bool has_content_size   = (flg & 0x08) != 0;
    bool has_dict_id        = (flg & 0x01) != 0;

    size_t pos = 6; // magic(4) + FLG(1) + BD(1)
    if (has_content_size) {
        if (pos + 8 > src_size) return false;
        uint64_t csz = static_cast<uint64_t>(rd_le32(src + pos)) |
                       (static_cast<uint64_t>(rd_le32(src + pos + 4)) << 32);
        if (csz > 0 && csz <= max_out) {
            out.reserve(static_cast<size_t>(csz));
        }
        pos += 8;
    }
    if (has_dict_id) {
        if (pos + 4 > src_size) return false;
        pos += 4;
    }
    if (pos + 1 > src_size) return false;
    pos += 1; // header checksum byte

    while (pos + 4 <= src_size) {
        uint32_t blk_sz = rd_le32(src + pos);
        pos += 4;
        if (blk_sz == 0) {
            return true; // EndMark
        }
        bool uncompressed = (blk_sz & 0x80000000U) != 0;
        uint32_t data_len = blk_sz & 0x7FFFFFFFU;
        if (pos + data_len > src_size) return false;

        if (uncompressed) {
            if (out.size() + data_len > max_out) return false;
            size_t old_sz = out.size();
            out.resize(old_sz + data_len);
            std::memcpy(out.data() + old_sz, src + pos, data_len);
        } else {
            if (!lz4_decompress_block_append(src + pos, data_len, out, max_out)) {
                return false;
            }
        }
        pos += data_len;
        if (has_block_checksum) {
            if (pos + 4 > src_size) return false;
            pos += 4;
        }
    }
    return !out.empty();
}

// Legacy LZ4 Frame (magic 0x184C2102)
bool lz4_decompress_legacy(const uint8_t* src, size_t src_size, std::vector<uint8_t>& out, size_t max_out) {
    if (src_size < 8 || rd_le32(src) != 0x184C2102U) return false;
    size_t pos = 4;
    while (pos + 4 <= src_size) {
        uint32_t blk_sz = rd_le32(src + pos);
        pos += 4;
        if (blk_sz == 0) break;
        if (pos + blk_sz > src_size) return false;
        if (!lz4_decompress_block_append(src + pos, blk_sz, out, max_out)) {
            return false;
        }
        pos += blk_sz;
    }
    return !out.empty();
}

bool has_nro0_magic(const std::vector<uint8_t>& buf) {
    return buf.size() >= 0x80 && std::memcmp(buf.data() + 0x10, "NRO0", 4) == 0;
}

// Reads and decompresses a Switch .nro or .nro.lz4 into an uncompressed NRO image in memory.
bool load_and_decompress_nro(const std::string& path, std::vector<uint8_t>& out_nro, std::string& out_fmt) {
    out_nro.clear();
    out_fmt.clear();

    std::ifstream f(path, std::ios::binary | std::ios::ate);
    if (!f.is_open()) {
        log_warn("[BrowserDll] No se pudo abrir %s", path.c_str());
        return false;
    }
    std::streamsize sz = f.tellg();
    if (sz < 0x80 || sz > 96 * 1024 * 1024) {
        log_warn("[BrowserDll] Tamano invalido para %s: %lld", path.c_str(), (long long)sz);
        return false;
    }
    f.seekg(0, std::ios::beg);
    std::vector<uint8_t> raw(static_cast<size_t>(sz));
    if (!f.read(reinterpret_cast<char*>(raw.data()), sz)) {
        log_warn("[BrowserDll] Error leyendo %s", path.c_str());
        return false;
    }
    f.close();

    constexpr size_t kMaxNroSize = 96 * 1024 * 1024;

    // Format 1: Plain NRO (or 23.0.0+ FlagCompress NRO with internal LZ4 frame at 0x1000)
    if (has_nro0_magic(raw)) {
        uint32_t nro_size  = rd_le32(raw.data() + 0x18);
        uint32_t nro_flags = rd_le32(raw.data() + 0x1C);
        if ((nro_flags & 2U) != 0 && raw.size() > 0x1004 && nro_size >= 0x1000 && nro_size <= kMaxNroSize) {
            std::vector<uint8_t> body;
            if (lz4_decompress_frame(raw.data() + 0x1000, raw.size() - 0x1000, body, kMaxNroSize)) {
                out_nro.resize(std::max<size_t>(nro_size, 0xC00 + body.size()), 0);
                std::memcpy(out_nro.data(), raw.data(), 0xC00);
                std::memcpy(out_nro.data() + 0xC00, body.data(), body.size());
                out_fmt = "nro_flagcompress_lz4frame";
                return true;
            }
        }
        out_nro = std::move(raw);
        out_fmt = "nro_raw";
        return true;
    }

    // Format 2: Standard LZ4 Frame
    if (rd_le32(raw.data()) == 0x184D2204U) {
        if (lz4_decompress_frame(raw.data(), raw.size(), out_nro, kMaxNroSize) && has_nro0_magic(out_nro)) {
            out_fmt = "lz4_frame";
            return true;
        }
        out_nro.clear();
    }

    // Format 3: Legacy LZ4 Frame
    if (rd_le32(raw.data()) == 0x184C2102U) {
        if (lz4_decompress_legacy(raw.data(), raw.size(), out_nro, kMaxNroSize) && has_nro0_magic(out_nro)) {
            out_fmt = "lz4_legacy";
            return true;
        }
        out_nro.clear();
    }

    // Format 4: Nintendo .nro.lz4 (4-byte uncompressed size prefix + raw LZ4 block)
    if (raw.size() > 8) {
        uint32_t sz_le = rd_le32(raw.data());
        uint32_t sz_be = rd_be32(raw.data());
        size_t cap = kMaxNroSize;
        if (sz_le >= 0x1000 && sz_le <= kMaxNroSize) cap = sz_le;
        else if (sz_be >= 0x1000 && sz_be <= kMaxNroSize) cap = sz_be;

        out_nro.reserve(cap);
        if (lz4_decompress_block_append(raw.data() + 4, raw.size() - 4, out_nro, kMaxNroSize) &&
            has_nro0_magic(out_nro)) {
            out_fmt = "nro_lz4_prefix4";
            return true;
        }
        out_nro.clear();

        // Format 5: 4-byte prefix + LZ4 frame
        if (rd_le32(raw.data() + 4) == 0x184D2204U) {
            if (lz4_decompress_frame(raw.data() + 4, raw.size() - 4, out_nro, kMaxNroSize) &&
                has_nro0_magic(out_nro)) {
                out_fmt = "nro_lz4_prefix4_frame";
                return true;
            }
            out_nro.clear();
        }
    }

    log_warn("[BrowserDll] Formato desconocido en %s (magic=%02X %02X %02X %02X %02X %02X %02X %02X)",
             path.c_str(), raw[0], raw[1], raw[2], raw[3], raw[4], raw[5], raw[6], raw[7]);
    return false;
}

std::string extract_module_id_trimmed(const std::vector<uint8_t>& nro) {
    if (nro.size() < 0x60) return "";
    const uint8_t* id = nro.data() + 0x40;
    int last = 31;
    while (last >= 0 && id[last] == 0) last--;
    if (last < 0) return "";
    std::string hex;
    hex.reserve((last + 1) * 2);
    char tmp[4];
    for (int i = 0; i <= last; ++i) {
        snprintf(tmp, sizeof(tmp), "%02X", id[i]);
        hex += tmp;
    }
    return hex;
}

std::string extract_module_id_full64(const std::vector<uint8_t>& nro) {
    if (nro.size() < 0x60) return "";
    const uint8_t* id = nro.data() + 0x40;
    std::string hex;
    hex.reserve(64);
    char tmp[4];
    for (int i = 0; i < 32; ++i) {
        snprintf(tmp, sizeof(tmp), "%02X", id[i]);
        hex += tmp;
    }
    return hex;
}

struct IpsPatchEntry {
    uint32_t offset = 0;
    std::vector<uint8_t> data;
};

bool load_ips_file(const std::string& path, std::vector<IpsPatchEntry>& entries) {
    entries.clear();
    std::ifstream f(path, std::ios::binary | std::ios::ate);
    if (!f.is_open()) return false;
    std::streamsize sz = f.tellg();
    if (sz < 8 || sz > 65536) return false;
    f.seekg(0, std::ios::beg);
    std::vector<uint8_t> buf(static_cast<size_t>(sz));
    if (!f.read(reinterpret_cast<char*>(buf.data()), sz)) return false;

    bool is_ips32 = false;
    if (std::memcmp(buf.data(), "IPS32", 5) == 0) {
        is_ips32 = true;
    } else if (std::memcmp(buf.data(), "PATCH", 5) == 0) {
        is_ips32 = false;
    } else {
        return false;
    }

    size_t pos = 5;
    while (pos < buf.size()) {
        if (is_ips32) {
            if (pos + 4 <= buf.size() && std::memcmp(buf.data() + pos, "EEOF", 4) == 0) break;
            if (pos + 6 > buf.size()) return false;
            uint32_t ofs = rd_be32(buf.data() + pos);
            pos += 4;
            uint16_t len = (static_cast<uint16_t>(buf[pos]) << 8) | buf[pos + 1];
            pos += 2;
            if (len == 0 || pos + len > buf.size()) return false;
            IpsPatchEntry e;
            e.offset = ofs;
            e.data.assign(buf.begin() + pos, buf.begin() + pos + len);
            entries.push_back(std::move(e));
            pos += len;
        } else {
            if (pos + 3 <= buf.size() && std::memcmp(buf.data() + pos, "EOF", 3) == 0) break;
            if (pos + 5 > buf.size()) return false;
            uint32_t ofs = (static_cast<uint32_t>(buf[pos]) << 16) |
                           (static_cast<uint32_t>(buf[pos + 1]) << 8) |
                           buf[pos + 2];
            pos += 3;
            uint16_t len = (static_cast<uint16_t>(buf[pos]) << 8) | buf[pos + 1];
            pos += 2;
            if (len == 0 || pos + len > buf.size()) return false;
            IpsPatchEntry e;
            e.offset = ofs;
            e.data.assign(buf.begin() + pos, buf.begin() + pos + len);
            entries.push_back(std::move(e));
            pos += len;
        }
    }
    return !entries.empty();
}

bool write_ips32_file(const std::string& path, const std::vector<IpsPatchEntry>& entries) {
    if (entries.empty()) return false;
    std::vector<uint8_t> out;
    out.insert(out.end(), {'I', 'P', 'S', '3', '2'});
    for (const auto& e : entries) {
        wr_be32(out, e.offset);
        wr_be16(out, static_cast<uint16_t>(e.data.size()));
        out.insert(out.end(), e.data.begin(), e.data.end());
    }
    out.insert(out.end(), {'E', 'E', 'O', 'F'});

    std::ofstream f(path, std::ios::binary | std::ios::trunc);
    if (!f.is_open()) return false;
    f.write(reinterpret_cast<const char*>(out.data()), static_cast<std::streamsize>(out.size()));
    f.flush();
    return f.good();
}

// Mask out PC-relative branch/addressing immediates so ARM64 code patterns match across core_0 / core_3 builds!
uint32_t arm64_reloc_mask(uint32_t insn) {
    // B / BL: op[31:26] = 000101 / 100101
    if ((insn & 0x7C000000U) == 0x14000000U) return 0xFC000000U;
    // ADR / ADRP: op[31] + [28:24] = 10000
    if ((insn & 0x1F000000U) == 0x10000000U) return 0x9F00001FU;
    // B.cond: [31:24] = 01010100
    if ((insn & 0xFF000010U) == 0x54000000U) return 0xFF00001FU;
    // CBZ / CBNZ: [30:25] = 011010
    if ((insn & 0x7E000000U) == 0x34000000U) return 0xFF00001FU;
    // TBZ / TBNZ: [30:25] = 011011
    if ((insn & 0x7E000000U) == 0x36000000U) return 0xFFF8001FU;
    // ADD/SUB immediate (often paired with ADRP for page-off reloc!) -> mask imm12 [21:10]
    if ((insn & 0x1F800000U) == 0x11000000U) return 0xFFC003FFU;
    // LDR/STR unsigned offset (often paired with ADRP for GOT/rodata!) -> mask imm12 [21:10]
    if ((insn & 0x3B000000U) == 0x39000000U) return 0xFFC003FFU;
    return 0xFFFFFFFFU;
}

struct Arm64Template {
    static constexpr int kBefore = 5;
    static constexpr int kAfter  = 5;
    static constexpr int kTotal  = kBefore + 1 + kAfter; // 11 instructions
    uint32_t expected[kTotal]{};
    uint32_t mask[kTotal]{};
    std::vector<uint8_t> replacement;
    uint32_t src_offset = 0;
};

void walk_dir_recursive(const std::string& dir, int depth, std::vector<std::string>& out_nros, std::vector<std::string>& out_certs) {
    if (depth > 6) return;
    DIR* d = opendir(dir.c_str());
    if (!d) return;

    while (struct dirent* ent = readdir(d)) {
        std::string name(ent->d_name);
        if (name == "." || name == "..") continue;
        std::string full = dir;
        if (!full.empty() && full.back() != '/' && full.back() != ':') full += '/';
        full += name;

        struct stat st{};
        if (stat(full.c_str(), &st) == 0 && S_ISDIR(st.st_mode)) {
            walk_dir_recursive(full, depth + 1, out_nros, out_certs);
        } else {
            std::string low = name;
            for (char& c : low) c = static_cast<char>(std::tolower(static_cast<unsigned char>(c)));
            if (low.find(".nro") != std::string::npos) {
                out_nros.push_back(full);
            } else if (low.find("cert") != std::string::npos || low.find("rootca") != std::string::npos ||
                       low.find(".pem") != std::string::npos || low.find(".bdf") != std::string::npos ||
                       low.find(".crt") != std::string::npos) {
                out_certs.push_back(full);
            }
        }
    }
    closedir(d);
}

std::string find_existing_ips_for_id(const std::string& dir, const std::string& id_trimmed, const std::string& id_full64) {
    struct stat st{};
    std::vector<std::string> cands = {id_trimmed, id_full64};
    if (id_full64.size() >= 32) cands.push_back(id_full64.substr(0, 32));
    if (id_full64.size() >= 40) cands.push_back(id_full64.substr(0, 40));
    for (const auto& c : cands) {
        if (c.empty()) continue;
        std::string p = join_path(dir, c + ".ips");
        if (stat(p.c_str(), &st) == 0) return p;
    }
    return "";
}

void log_arm64_window(const char* tag, const std::vector<uint8_t>& nro, uint32_t center_ofs) {
    if (center_ofs < 0x10 || center_ofs + 0x20 > nro.size()) return;
    uint32_t start = (center_ofs >= 0x14) ? (center_ofs - 0x14) : 0;
    std::string line;
    char tmp[32];
    for (uint32_t ofs = start; ofs <= center_ofs + 0x14 && ofs + 4 <= nro.size(); ofs += 4) {
        uint32_t w = rd_le32(nro.data() + ofs);
        snprintf(tmp, sizeof(tmp), "%s%08X", (ofs == center_ofs ? "*" : " "), w);
        line += tmp;
    }
    log_info("[BrowserDll] %s @0x%08X:%s", tag, center_ofs, line.c_str());
}

// Heuristic scanner for curl_easy_setopt(curl, CURLOPT_SSL_VERIFYPEER(0x40) / CURLOPT_SSL_VERIFYHOST(0x51), val)
void scan_curl_ssl_options(const std::string& label, const std::vector<uint8_t>& nro,
                           uint32_t text_ofs, uint32_t text_end,
                           std::vector<IpsPatchEntry>& out_heuristic) {
    // ARM64: mov w1, #0x40 => 0x52800801; mov w1, #0x51 => 0x52800A21
    constexpr uint32_t kMovW1_0x40 = 0x52800801U;
    constexpr uint32_t kMovW1_0x51 = 0x52800A21U;

    std::vector<uint32_t> pos40, pos51;
    for (uint32_t ofs = text_ofs; ofs + 4 <= text_end; ofs += 4) {
        uint32_t insn = rd_le32(nro.data() + ofs);
        if (insn == kMovW1_0x40) pos40.push_back(ofs);
        else if (insn == kMovW1_0x51) pos51.push_back(ofs);
    }

    int paired = 0;
    for (uint32_t p40 : pos40) {
        for (uint32_t p51 : pos51) {
            uint32_t diff = (p40 > p51) ? (p40 - p51) : (p51 - p40);
            if (diff <= 0x80) {
                paired++;
                log_info("[BrowserDll] [%s] PAR curl SSL detectado: VERIFYPEER(0x40)@0x%08X VERIFYHOST(0x51)@0x%08X (diff=0x%X)",
                         label.c_str(), p40, p51, diff);
                log_arm64_window("VERIFYPEER", nro, p40);
                log_arm64_window("VERIFYHOST", nro, p51);

                // Look within -16..+8 bytes of each mov w1,#0x40/#0x51 for a w2 write (mov/ldr/bic/orr -> rd == 2)
                auto find_w2_setter = [&](uint32_t anchor) -> uint32_t {
                    uint32_t lo = (anchor >= 0x10) ? (anchor - 0x10) : text_ofs;
                    uint32_t hi = std::min<uint32_t>(anchor + 0x0C, text_end - 4);
                    // Search backwards first (most common: setup w2 just before or right after mov w1)
                    for (uint32_t cur = anchor; cur >= lo; cur -= 4) {
                        if (cur == anchor) continue;
                        uint32_t w = rd_le32(nro.data() + cur);
                        if ((w & 0x1FU) == 2U) {
                            // Exclude branches / stores / cmp (rd=31)
                            uint32_t op = (w >> 24) & 0xFFU;
                            if (op == 0x52 || op == 0x2A || op == 0x0A || op == 0xAA || op == 0xD2 ||
                                op == 0x39 || op == 0xB9 || op == 0x1A) {
                                return cur;
                            }
                        }
                        if (cur < 4) break;
                    }
                    for (uint32_t cur = anchor + 4; cur <= hi; cur += 4) {
                        uint32_t w = rd_le32(nro.data() + cur);
                        if ((w & 0x7C000000U) == 0x14000000U) break; // stop at BL
                        if ((w & 0x1FU) == 2U) {
                            uint32_t op = (w >> 24) & 0xFFU;
                            if (op == 0x52 || op == 0x2A || op == 0x0A || op == 0xAA || op == 0xD2 ||
                                op == 0x39 || op == 0xB9 || op == 0x1A) {
                                return cur;
                            }
                        }
                    }
                    return 0;
                };

                uint32_t w2_40 = find_w2_setter(p40);
                uint32_t w2_51 = find_w2_setter(p51);
                const std::vector<uint8_t> mov_w2_wzr = {0xE2, 0x03, 0x1F, 0x2A};
                if (w2_40 != 0) out_heuristic.push_back({w2_40, mov_w2_wzr});
                if (w2_51 != 0 && w2_51 != w2_40) out_heuristic.push_back({w2_51, mov_w2_wzr});
            }
        }
    }
    log_info("[BrowserDll] [%s] Escaneo curl SSL: mov_w1_0x40=%zu mov_w1_0x51=%zu pares=%d",
             label.c_str(), pos40.size(), pos51.size(), paired);
}

} // namespace

BrowserAutoPatchReport inspect_and_autopatch_browser_dll(const std::string& base_dir, const Config& cfg) {
    BrowserAutoPatchReport rep;
    log_info("=== Iniciando inspeccion/auto-parcheo de BrowserDll (0100000000000803) ===");

    Result rc = romfsMountFromDataArchive(0x0100000000000803ULL, NcmStorageId_BuiltInSystem, "browserdll");
    if (R_FAILED(rc)) {
        log_warn("[BrowserDll] romfsMountFromDataArchive(0x0100000000000803) fallo: rc=0x%x", rc);
        rep.summary = "No se pudo montar BrowserDll (rc)";
        return rep;
    }

    struct ScopedUnmount {
        ~ScopedUnmount() { romfsUnmount("browserdll"); }
    } guard;

    std::vector<std::string> nro_files, cert_files;
    walk_dir_recursive("browserdll:/", 0, nro_files, cert_files);
    std::sort(nro_files.begin(), nro_files.end());

    log_info("[BrowserDll] Archivos encontrados: %zu NROs, %zu archivos cert/ca",
             nro_files.size(), cert_files.size());
    for (const auto& c : cert_files) {
        log_info("[BrowserDll]   Cert/CA: %s", c.c_str());
    }
    for (const auto& p : nro_files) {
        struct stat st{};
        stat(p.c_str(), &st);
        log_info("[BrowserDll]   NRO: %s (%lld bytes)", p.c_str(), (long long)st.st_size);
    }

    // Filter to webkit_wkc / oss_wkc NROs (and keep order so we examine already-patched ones first!)
    std::vector<std::string> target_nros;
    for (const auto& p : nro_files) {
        std::string low = p;
        for (char& c : low) c = static_cast<char>(std::tolower(static_cast<unsigned char>(c)));
        if (low.find("webkit_wkc") != std::string::npos || low.find("oss_wkc") != std::string::npos) {
            target_nros.push_back(p);
        }
    }

    struct PendingNro {
        std::string path;
        std::string module_id;
        std::string module_id64;
    };

    std::vector<Arm64Template> templates;
    std::vector<PendingNro> unpatched_webkits;
    std::string local_browser_dir = join_path(base_dir, cfg.browser_patches_dir);

    // Pass 1: Identify all target NROs, extract templates from any that ALREADY have an .ips patch!
    for (const auto& path : target_nros) {
        std::vector<uint8_t> nro;
        std::string fmt;
        if (!load_and_decompress_nro(path, nro, fmt)) {
            continue;
        }
        rep.nros_found++;

        uint32_t text_ofs  = rd_le32(nro.data() + 0x20);
        uint32_t text_size = rd_le32(nro.data() + 0x24);
        uint32_t nro_flags = rd_le32(nro.data() + 0x1C);
        uint32_t text_end  = std::min<uint32_t>(text_ofs + text_size, static_cast<uint32_t>(nro.size()));
        std::string id_trim = extract_module_id_trimmed(nro);
        std::string id_full = extract_module_id_full64(nro);

        std::string ips_path = find_existing_ips_for_id(BROWSER_PATCH_DEST_DIR, id_trim, id_full);
        if (ips_path.empty()) {
            ips_path = find_existing_ips_for_id(local_browser_dir, id_trim, id_full);
        }

        log_info("[BrowserDll] %s | fmt=%s size=%zu flags=0x%X text=0x%X+0x%X | ModuleId=%s | IPS=%s",
                 path.c_str(), fmt.c_str(), nro.size(), nro_flags, text_ofs, text_size,
                 id_trim.c_str(), ips_path.empty() ? "NINGUNO!" : ips_path.c_str());

        if (!ips_path.empty()) {
            rep.nros_matched_existing++;
            // CRITICAL: Atmosphere patcher_api.cpp requires ALL non-zero ModuleId bytes in the .ips filename!
            // Some community patches (e.g. PR #52) truncate 20-byte (40-hex) IDs to 16 bytes (32-hex),
            // causing Atmosphere ro to silently skip them! Auto-promote to full trimmed ModuleId filename.
            std::string canonical_ams = join_path(BROWSER_PATCH_DEST_DIR, id_trim + ".ips");
            struct stat st_canon{};
            if (!id_trim.empty() && stat(canonical_ams.c_str(), &st_canon) != 0) {
                ensure_dir_recursive(BROWSER_PATCH_DEST_DIR);
                std::ifstream src_f(ips_path, std::ios::binary);
                std::ofstream dst_f(canonical_ams, std::ios::binary | std::ios::trunc);
                if (src_f.is_open() && dst_f.is_open()) {
                    dst_f << src_f.rdbuf();
                    dst_f.flush();
                    rep.nros_autopatched++;
                    log_info("[BrowserDll] CORREGIDO nombre truncado IPS -> %s (desde %s)!",
                             canonical_ams.c_str(), ips_path.c_str());
                }
                std::string canonical_loc = join_path(local_browser_dir, id_trim + ".ips");
                if (stat(canonical_loc.c_str(), &st_canon) != 0) {
                    std::ifstream src_f2(ips_path, std::ios::binary);
                    std::ofstream dst_f2(canonical_loc, std::ios::binary | std::ios::trunc);
                    if (src_f2.is_open() && dst_f2.is_open()) {
                        dst_f2 << src_f2.rdbuf();
                        dst_f2.flush();
                    }
                }
            }

            std::vector<IpsPatchEntry> entries;
            if (load_ips_file(ips_path, entries)) {
                log_info("[BrowserDll]   Parche existente %s tiene %zu entradas:", ips_path.c_str(), entries.size());
                for (const auto& e : entries) {
                    log_arm64_window("IPS_ORIG", nro, e.offset);
                    if (e.data.size() == 4 && e.offset >= Arm64Template::kBefore * 4 &&
                        e.offset + (Arm64Template::kAfter + 1) * 4 <= nro.size()) {
                        Arm64Template tmpl;
                        tmpl.src_offset = e.offset;
                        tmpl.replacement = e.data;
                        for (int k = -Arm64Template::kBefore; k <= Arm64Template::kAfter; ++k) {
                            uint32_t w = rd_le32(nro.data() + e.offset + k * 4);
                            uint32_t m = arm64_reloc_mask(w);
                            tmpl.expected[k + Arm64Template::kBefore] = w & m;
                            tmpl.mask[k + Arm64Template::kBefore]     = m;
                        }
                        templates.push_back(std::move(tmpl));
                    }
                }
            }
            // Also scan curl SSL pairs in already-patched NRO so we see if any pair was missed!
            std::vector<IpsPatchEntry> dummy;
            scan_curl_ssl_options(id_trim, nro, text_ofs, text_end, dummy);
        } else {
            unpatched_webkits.push_back({path, id_trim, id_full});
        }
        // nro buffer freed here -> low peak RAM!
    }

    // Pass 2: Auto-generate IPS32 patches for any unpatched webkit_wkc/oss_wkc NROs (e.g. core_0!)
    if (!unpatched_webkits.empty()) {
        ensure_dir_recursive(BROWSER_PATCH_DEST_DIR);
        ensure_dir_recursive(local_browser_dir);
    }

    for (const auto& pend : unpatched_webkits) {
        std::vector<uint8_t> nro;
        std::string fmt;
        if (!load_and_decompress_nro(pend.path, nro, fmt)) continue;

        uint32_t text_ofs  = rd_le32(nro.data() + 0x20);
        uint32_t text_size = rd_le32(nro.data() + 0x24);
        uint32_t text_end  = std::min<uint32_t>(text_ofs + text_size, static_cast<uint32_t>(nro.size()));

        std::vector<IpsPatchEntry> generated;

        // Strategy 1: Exact ARM64 template mirroring from sibling patched NRO (core_3 -> core_0)
        if (!templates.empty()) {
            for (const auto& tmpl : templates) {
                uint32_t scan_start = std::max<uint32_t>(text_ofs, Arm64Template::kBefore * 4);
                uint32_t scan_end   = (text_end > (Arm64Template::kAfter + 1) * 4)
                                      ? (text_end - (Arm64Template::kAfter + 1) * 4) : 0;
                std::vector<uint32_t> hit_offsets;
                for (uint32_t ofs = scan_start; ofs <= scan_end; ofs += 4) {
                    bool ok = true;
                    for (int k = -Arm64Template::kBefore; k <= Arm64Template::kAfter; ++k) {
                        uint32_t w = rd_le32(nro.data() + ofs + k * 4);
                        int idx = k + Arm64Template::kBefore;
                        if ((w & tmpl.mask[idx]) != tmpl.expected[idx]) {
                            ok = false;
                            break;
                        }
                    }
                    if (ok) {
                        hit_offsets.push_back(ofs);
                        log_info("[BrowserDll] [AUTO-MATCH] %s: template(0x%08X) -> hit #%zu @0x%08X",
                                 pend.module_id.c_str(), tmpl.src_offset, hit_offsets.size(), ofs);
                        log_arm64_window("AUTO_HIT", nro, ofs);
                    }
                }
                if (!hit_offsets.empty() && hit_offsets.size() <= 4) {
                    for (uint32_t hofs : hit_offsets) {
                        bool dup = false;
                        for (const auto& g : generated) {
                            if (g.offset == hofs) { dup = true; break; }
                        }
                        if (!dup) {
                            generated.push_back({hofs, tmpl.replacement});
                        }
                    }
                }
            }
        }

        // Strategy 2: Heuristic curl VERIFYPEER/VERIFYHOST scanner (always logs, uses if template gave 0)
        std::vector<IpsPatchEntry> heur;
        scan_curl_ssl_options(pend.module_id, nro, text_ofs, text_end, heur);
        if (generated.empty() && !heur.empty()) {
            log_info("[BrowserDll] Usando %zu parches heuristicos curl SSL para %s",
                     heur.size(), pend.module_id.c_str());
            generated = heur;
        }

        if (!generated.empty() && !pend.module_id.empty()) {
            std::sort(generated.begin(), generated.end(),
                      [](const IpsPatchEntry& a, const IpsPatchEntry& b) { return a.offset < b.offset; });
            std::string dst_ams = join_path(BROWSER_PATCH_DEST_DIR, pend.module_id + ".ips");
            std::string dst_loc = join_path(local_browser_dir, pend.module_id + ".ips");
            if (write_ips32_file(dst_ams, generated)) {
                write_ips32_file(dst_loc, generated);
                rep.nros_autopatched++;
                log_info("[BrowserDll] AUTO-PARCHE GENERADO E INSTALADO: %s (%zu entradas)!",
                         dst_ams.c_str(), generated.size());
            } else {
                log_error("[BrowserDll] Fallo escribiendo auto-parche en %s", dst_ams.c_str());
            }
        } else {
            log_warn("[BrowserDll] No se pudo auto-parchear %s (%s): templates=%zu heur=%zu",
                     pend.path.c_str(), pend.module_id.c_str(), templates.size(), heur.size());
        }
    }

    char buf[160];
    snprintf(buf, sizeof(buf), "BrowserDll: %d NROs (%d OK, +%d auto)",
             rep.nros_found, rep.nros_matched_existing, rep.nros_autopatched);
    rep.summary = buf;
    log_info("=== Fin inspeccion BrowserDll: %s ===", rep.summary.c_str());
    return rep;
}

} // namespace overture
