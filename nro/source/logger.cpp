#include "overture.hpp"

#include <cstdio>
#include <cstdarg>
#include <ctime>
#include <deque>
#include <mutex>

namespace overture {

namespace {
FILE* g_log_file = nullptr;
std::deque<std::string> g_recent;
constexpr size_t MAX_RECENT = 64;

void write_log_line(const char* level, const char* fmt, va_list args) {
    char msg[1024];
    vsnprintf(msg, sizeof(msg), fmt, args);

    time_t now = time(nullptr);
    struct tm tm_now;
    localtime_r(&now, &tm_now);
    char ts[32];
    strftime(ts, sizeof(ts), "%Y-%m-%d %H:%M:%S", &tm_now);

    char full[1100];
    snprintf(full, sizeof(full), "[%s] [%s] %s", ts, level, msg);

    if (g_log_file) {
        fprintf(g_log_file, "%s\n", full);
        fflush(g_log_file);
    }

    char short_line[128];
    snprintf(short_line, sizeof(short_line), "[%s] %.115s", level, msg);
    g_recent.push_back(short_line);
    while (g_recent.size() > MAX_RECENT) {
        g_recent.pop_front();
    }
}
} // namespace

void log_init(const std::string& log_file_path) {
    if (g_log_file) {
        fclose(g_log_file);
        g_log_file = nullptr;
    }
    g_log_file = fopen(log_file_path.c_str(), "a");
    if (g_log_file) {
        fprintf(g_log_file, "\n============================================================\n");
        fflush(g_log_file);
    }
    log_info("OvertureNX v%s iniciado. Log: %s", APP_VERSION, log_file_path.c_str());
}

void log_close() {
    if (g_log_file) {
        log_info("Cerrando OvertureNX.");
        fflush(g_log_file);
        fclose(g_log_file);
        g_log_file = nullptr;
    }
}

void log_info(const char* fmt, ...) {
    va_list args;
    va_start(args, fmt);
    write_log_line("INFO", fmt, args);
    va_end(args);
}

void log_warn(const char* fmt, ...) {
    va_list args;
    va_start(args, fmt);
    write_log_line("WARN", fmt, args);
    va_end(args);
}

void log_error(const char* fmt, ...) {
    va_list args;
    va_start(args, fmt);
    write_log_line("ERR ", fmt, args);
    va_end(args);
}

std::vector<std::string> log_recent_lines(size_t max_lines) {
    std::vector<std::string> out;
    size_t start = g_recent.size() > max_lines ? g_recent.size() - max_lines : 0;
    for (size_t i = start; i < g_recent.size(); ++i) {
        out.push_back(g_recent[i]);
    }
    return out;
}

} // namespace overture
