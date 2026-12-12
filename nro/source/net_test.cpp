#include "overture.hpp"

#include <switch.h>
#include <arpa/inet.h>
#include <fcntl.h>
#include <netdb.h>
#include <sys/select.h>
#include <sys/socket.h>
#include <unistd.h>
#include <cerrno>
#include <cstring>

namespace overture {

namespace {

bool tcp_connect_timeout(const std::string& ip, int port, int timeout_sec, int& out_fd, std::string& out_err) {
    out_fd = -1;
    int fd = socket(AF_INET, SOCK_STREAM, 0);
    if (fd < 0) {
        out_err = "socket() fallo";
        return false;
    }

    int flags = fcntl(fd, F_GETFL, 0);
    fcntl(fd, F_SETFL, flags | O_NONBLOCK);

    struct sockaddr_in addr{};
    addr.sin_family = AF_INET;
    addr.sin_port = htons(static_cast<uint16_t>(port));
    inet_pton(AF_INET, ip.c_str(), &addr.sin_addr);

    int rc = connect(fd, reinterpret_cast<struct sockaddr*>(&addr), sizeof(addr));
    if (rc < 0 && errno != EINPROGRESS) {
        out_err = std::string("connect errno=") + std::to_string(errno);
        close(fd);
        return false;
    }

    if (rc != 0) {
        fd_set wfds;
        FD_ZERO(&wfds);
        FD_SET(fd, &wfds);
        struct timeval tv{};
        tv.tv_sec = timeout_sec;
        tv.tv_usec = 0;

        int sel = select(fd + 1, nullptr, &wfds, nullptr, &tv);
        if (sel <= 0) {
            out_err = (sel == 0) ? "Timeout (" + std::to_string(timeout_sec) + "s)" : "select() error";
            close(fd);
            return false;
        }
        int so_err = 0;
        socklen_t len = sizeof(so_err);
        getsockopt(fd, SOL_SOCKET, SO_ERROR, &so_err, &len);
        if (so_err != 0) {
            out_err = "Rechazado/Error SO_ERROR=" + std::to_string(so_err);
            close(fd);
            return false;
        }
    }

    // Restore blocking with recv/send timeout
    fcntl(fd, F_SETFL, flags);
    struct timeval io_tv{};
    io_tv.tv_sec = timeout_sec;
    io_tv.tv_usec = 0;
    setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &io_tv, sizeof(io_tv));
    setsockopt(fd, SOL_SOCKET, SO_SNDTIMEO, &io_tv, sizeof(io_tv));

    out_fd = fd;
    return true;
}

std::string resolve_single_host(const char* host) {
    struct addrinfo hints{};
    hints.ai_family = AF_INET;
    hints.ai_socktype = SOCK_STREAM;
    struct addrinfo* res = nullptr;
    int rc = getaddrinfo(host, nullptr, &hints, &res);
    if (rc != 0 || !res) {
        return std::string("ERR(") + std::to_string(rc) + ")";
    }
    char buf[INET_ADDRSTRLEN] = {};
    auto* sin = reinterpret_cast<struct sockaddr_in*>(res->ai_addr);
    inet_ntop(AF_INET, &(sin->sin_addr), buf, sizeof(buf));
    freeaddrinfo(res);
    return buf;
}

} // namespace

std::string get_switch_ip_string() {
    u32 ip = 0;
    Result rc = nifmGetCurrentIpAddress(&ip);
    if (R_FAILED(rc) || ip == 0) {
        return "Sin red";
    }
    struct in_addr in{};
    in.s_addr = ip;
    char buf[INET_ADDRSTRLEN] = {};
    inet_ntop(AF_INET, &in, buf, sizeof(buf));
    return buf;
}

NetTestResult run_network_diagnostics(const Config& cfg) {
    NetTestResult r;
    log_info("=== Iniciando diagnostico de red ===");

    r.switch_ip = get_switch_ip_string();
    r.wifi_connected = (r.switch_ip != "Sin red");
    log_info("IP local Switch: %s", r.switch_ip.c_str());

    std::string target;
    auto res_ip = resolve_server_ip(cfg, target);
    if (!res_ip.ok) {
        r.port80_detail = res_ip.message;
        r.port443_detail = res_ip.message;
        return r;
    }
    r.target_ip = target;
    log_info("Servidor destino: %s (HTTP:%d, HTTPS:%d)", target.c_str(), cfg.server_http_port, cfg.server_https_port);

    // 1. Test HTTP port 80 (/health)
    {
        int fd = -1;
        std::string err;
        if (tcp_connect_timeout(target, cfg.server_http_port, 3, fd, err)) {
            std::string req = "GET /health HTTP/1.1\r\nHost: " + target + "\r\nUser-Agent: OvertureNX/" + APP_VERSION + "\r\nConnection: close\r\n\r\n";
            send(fd, req.data(), req.size(), 0);
            char buf[512] = {};
            ssize_t n = recv(fd, buf, sizeof(buf) - 1, 0);
            close(fd);
            if (n > 0) {
                std::string resp(buf, static_cast<size_t>(n));
                size_t nl = resp.find("\r\n");
                std::string first_line = (nl != std::string::npos) ? resp.substr(0, nl) : resp.substr(0, 48);
                r.port80_ok = (first_line.find("200") != std::string::npos);
                r.port80_detail = first_line;
                log_info("HTTP :%d respuesta: %s", cfg.server_http_port, first_line.c_str());
            } else {
                r.port80_ok = true;
                r.port80_detail = "TCP abierto (sin respuesta HTTP)";
                log_warn("HTTP :%d TCP conectado pero recv=%zd", cfg.server_http_port, n);
            }
        } else {
            r.port80_ok = false;
            r.port80_detail = err;
            log_error("HTTP :%d fallo: %s", cfg.server_http_port, err.c_str());
        }
    }

    // 2. Test HTTPS port 443 (TCP reachability)
    {
        int fd = -1;
        std::string err;
        if (tcp_connect_timeout(target, cfg.server_https_port, 3, fd, err)) {
            close(fd);
            r.port443_ok = true;
            r.port443_detail = "TCP OK (Puerto 443 accesible)";
            log_info("HTTPS :%d TCP conectado correctamente.", cfg.server_https_port);
        } else {
            r.port443_ok = false;
            r.port443_detail = err;
            log_error("HTTPS :%d fallo: %s", cfg.server_https_port, err.c_str());
        }
    }

    // 3. Test live DNS resolution under dns.mitm
    r.dns_accounts_ip = resolve_single_host("accounts.nintendo.com");
    r.dns_baas_ip = resolve_single_host("m-lp1.baas.nintendo.com");
    r.dns_ctest_ip = resolve_single_host("ctest.cdn.nintendo.net");
    log_info("DNS accounts.nintendo.com -> %s", r.dns_accounts_ip.c_str());
    log_info("DNS m-lp1.baas.nintendo.com -> %s", r.dns_baas_ip.c_str());
    log_info("DNS ctest.cdn.nintendo.net -> %s", r.dns_ctest_ip.c_str());
    log_info("=== Fin diagnostico de red ===");

    return r;
}

} // namespace overture
