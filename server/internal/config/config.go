package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

type ServerSection struct {
	Name         string `yaml:"name"`
	PublicHost   string `yaml:"public_host"`
	PortalDomain string `yaml:"portal_domain"`
	HTTPAddr     string `yaml:"http_addr"`
	HTTPSAddr    string `yaml:"https_addr"`
}

type DatabaseSection struct {
	Path string `yaml:"path"`
}

type CertsSection struct {
	Dir       string   `yaml:"dir"`
	ExtraSANs []string `yaml:"extra_sans"`
}

type NNCSSection struct {
	Enabled          bool   `yaml:"enabled"`
	PrimaryUDPAddr   string `yaml:"primary_udp_addr"`
	SecondaryUDPAddr string `yaml:"secondary_udp_addr"`
	RelayUDPAddr     string `yaml:"relay_udp_addr"`
}

type LoggingSection struct {
	File        string `yaml:"file"`
	VerboseHTTP bool   `yaml:"verbose_http"`
	VerboseNEX  bool   `yaml:"verbose_nex"`
	VerboseNNCS bool   `yaml:"verbose_nncs"`
}

type Config struct {
	Server     ServerSection   `yaml:"server"`
	Database   DatabaseSection `yaml:"database"`
	Certs      CertsSection    `yaml:"certs"`
	NNCS       NNCSSection     `yaml:"nncs"`
	Logging    LoggingSection  `yaml:"logging"`
	TitlesFile string          `yaml:"titles_file"`
	Titles     map[string]TitleInfo `yaml:"-"`
}

type TitleInfo struct {
	Name         string `json:"name"`
	Short        string `json:"short"`
	GameServerID string `json:"game_server_id,omitempty"`
	AccessKey    string `json:"access_key,omitempty"`
	Icon         string `json:"icon,omitempty"`
	CoverURL     string `json:"cover_url,omitempty"`
	IconURL      string `json:"icon_url,omitempty"`
}

func Default() *Config {
	return &Config{
		Server: ServerSection{
			Name:       "OvertureNX - Red Privada",
			PublicHost: "192.168.1.100",
			HTTPAddr:   "0.0.0.0:80",
			HTTPSAddr:  "0.0.0.0:443",
		},
		Database: DatabaseSection{
			Path: "data/overture.db",
		},
		Certs: CertsSection{
			Dir:       "certs",
			ExtraSANs: []string{"127.0.0.1", "localhost"},
		},
		NNCS: NNCSSection{
			Enabled:          true,
			PrimaryUDPAddr:   "0.0.0.0:10025",
			SecondaryUDPAddr: "0.0.0.0:10125",
			RelayUDPAddr:     "0.0.0.0:10200",
		},
		Logging: LoggingSection{
			File:        "logs/server.log",
			VerboseHTTP: true,
			VerboseNEX:  true,
			VerboseNNCS: true,
		},
		TitlesFile: "data/titles.json",
		Titles:     map[string]TitleInfo{},
	}
}

func Load(path string) (*Config, error) {
	cfg := Default()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			cfg.loadTitles(filepath.Dir(path))
			return cfg, nil
		}
		return nil, err
	}
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, err
	}
	cfg.loadTitles(filepath.Dir(path))
	return cfg, nil
}

func (c *Config) loadTitles(baseDir string) {
	c.Titles = map[string]TitleInfo{}
	candidates := []string{c.TitlesFile}
	if !filepath.IsAbs(c.TitlesFile) && baseDir != "" && baseDir != "." {
		candidates = append(candidates, filepath.Join(baseDir, c.TitlesFile))
	}
	for _, p := range candidates {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var m map[string]TitleInfo
		if err := json.Unmarshal(raw, &m); err == nil {
			for k, v := range m {
				c.Titles[strings.ToLower(strings.TrimSpace(k))] = v
			}
			return
		}
	}
}

func (c *Config) LookupTitle(titleID string) TitleInfo {
	tid := strings.ToLower(strings.TrimSpace(titleID))
	tid = strings.TrimPrefix(tid, "0x")
	if info, ok := c.Titles[tid]; ok {
		return info
	}
	if tid == "" || tid == "0000000000000000" {
		return TitleInfo{Name: "En línea (Menú HOME)", Short: "HOME", Icon: "🎮"}
	}
	return TitleInfo{Name: "Título " + strings.ToUpper(tid), Short: tid, Icon: "🕹️"}
}
