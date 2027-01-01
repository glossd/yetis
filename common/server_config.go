package common

import (
	"fmt"
	"io"
	"net/smtp"
	"os"
	"path"
	"reflect"
	yaml "sigs.k8s.io/yaml/goyaml.v2"
)

const YetisDefaultDir = "/opt/yetis"
const YetisLogFileName = "yetis.log"
const YetisDbFileName = "yetis.db"
const YetisSocketFileName = "yetis.sock"

type DaemonType string

const (
	Systemd DaemonType = "systemd"
	Nohup   DaemonType = "nohup"
)

type YetisConfig struct {
	Logdir string
	Dbdir  string
	// Potentially will allow to set the users its own linux owner. Undocumented intentionally.
	SecureSocketdir string
	// systemd,nohup
	Daemon     DaemonType
	Deployment GlobalDeploymentConfig
	Alerting   Alerting
}

func (yc YetisConfig) WithDefaults() YetisConfig {
	if IsRoot() {
		if yc.Logdir == "" {
			yc.Logdir = YetisDefaultDir
		}
		if yc.Dbdir == "" {
			yc.Dbdir = YetisDefaultDir
		}
		if yc.Dbdir == "in-memory" {
			yc.Dbdir = ""
		}
		if yc.SecureSocketdir == "" {
			yc.SecureSocketdir = YetisDefaultDir
		}
	}

	// for non-root users
	if yc.SecureSocketdir == "" {
		yc.SecureSocketdir = "/tmp"
	}
	if yc.Logdir == "" {
		yc.Logdir = "/tmp"
	}

	return yc
}

func (yc YetisConfig) IsDBinMemory() bool {
	return yc.Dbdir == ""
}

func (yc YetisConfig) LogFilePath() string {
	return path.Join(yc.Logdir, YetisLogFileName)
}

type GlobalDeploymentConfig struct {
	Username string
}

type Alerting struct {
	Mail Mail
}

func (a Alerting) Send(title, description string) error {
	var errStr string
	if a.Mail.Validate() == nil {
		err := a.Mail.Send(title, description)
		if err != nil {
			errStr += err.Error() + " + "
		}
	}
	if errStr != "" {
		return fmt.Errorf("alert failure: %s", errStr)
	}
	return nil
}

type Mail struct {
	Host     string
	Port     int
	From     string
	To       []string
	Username string
	Password string
}

func (m Mail) Validate() error {
	if m.Host == "" {
		return fmt.Errorf("mail: host can't be empty")
	}
	if m.From == "" {
		return fmt.Errorf("mail: from field can't be empty")
	}
	if len(m.To) == 0 {
		return fmt.Errorf("mail: to field can't be empty")
	}
	return nil
}

func (m Mail) Send(title, description string) error {
	smtpAuth := smtp.PlainAuth("", m.Username, m.Password, m.Host)
	address := fmt.Sprintf("%s:%d", m.Host, m.Port)
	msg := fmt.Sprintf("From: %s\nSubject: %s\n\n%s", m.From, title, description)
	return smtp.SendMail(address, smtpAuth, m.From, m.To, []byte(msg))
}

func ReadServerConfig(path string) (YetisConfig, error) {
	f, err := os.Open(path)
	if err != nil {
		return YetisConfig{}, fmt.Errorf("couldn't open server config: %s", err)
	}
	defer f.Close()
	conf, err := readServerConfig(f)
	if err != nil {
		return YetisConfig{}, err
	}

	return conf.WithDefaults(), nil
}

func readServerConfig(f io.Reader) (YetisConfig, error) {
	str, err := io.ReadAll(f)
	if err != nil {
		return YetisConfig{}, fmt.Errorf("couldn't read server config: %s", err)
	}
	var c YetisConfig
	err = yaml.Unmarshal(str, &c)
	if err != nil {
		return YetisConfig{}, fmt.Errorf("failed to unmarshal config: %s", err)
	}
	if !reflect.ValueOf(c.Alerting.Mail).IsZero() {
		err = c.Alerting.Mail.Validate()
		if err != nil {
			return YetisConfig{}, fmt.Errorf("mail validation failed: %s", err)
		}
	}
	return c, nil
}
