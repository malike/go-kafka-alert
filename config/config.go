package config

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"log"
	"strings"
)

const (
	// SUCCESS Log Level
	SUCCESS = "SUCCESS"
	// FAILED Log Level
	FAILED = "FAILED"
	// TRACE Log Level
	TRACE = "TRACE"
	// ERROR Log Level
	ERROR = "ERROR"
	// WARNING Log Level
	WARNING = "WARNING"
	// INFO Log Level
	INFO = "INFO"
)

var (
	// Error Logger
	Error *log.Logger
	// Info Logger
	Info *log.Logger
	// Warning Logger
	Warning *log.Logger
	// Trace Logger
	Trace *log.Logger
	// LogLevel default value "ERROR"
	LogLevel = "ERROR"
	// ConfigProfile config profile
	ConfigProfile string
	// ApplicationName application name
	ApplicationName string
	// ConfigServer base url
	ConfigServer string
	// AppConfiguration configuration
	AppConfiguration, _ = LoadConfiguration()
)

// SMTPConfig represents SMTPConfig Properties
type SMTPConfig struct {
	Host        string `json:"smtpServerHost"`
	Port        int    `json:"smtpServerPort"`
	Username    string `json:"emailAuthUserName"`
	Password    string `json:"emailAuthPassword"`
	EmailFrom   string `json:"emailFrom"`
	EmailSender string `json:"emailSender"`
	TLS         bool   `json:"tls"`
}

// SMSConfig represents Twilio SMS Config Properties
type SMSConfig struct {
	UserName   string `json:"twilioAccountId"`
	Password   string `json:"twilioAuthToken"`
	SenderName string `json:"smsSender"`
}

// WebhookConfig represents Webhook Config Properties
type WebhookConfig struct {
	AppURL string `json:"appURL"`
	AppKey string `json:"appKey"`
}

// KafkaConfig represents Apache Kafka Config Properties
type KafkaConfig struct {
	BootstrapServers string `json:"bootstrapServers"`
	KafkaTopic       string `json:"kafkaTopic"`
	KafkaTopicConfig string `json:"kafkaTopicConfig"`
	KafkaGroupID     string `json:"kafkaGroupId"`
	KafkaTimeout     int    `json:"kafkaTimeout"`
}

// DBConfig represents MongoDB Config Properties
type DBConfig struct {
	MongoHost       string `json:"mongoHost"`
	MongoPort       int    `json:"mongoPort"`
	MongoDBUsername string `json:"mongoDBUsername"`
	MongoDBPassword string `json:"mongoDBPassword"`
	MongoDB         string `json:"mongoDB"`
	Collection      string `json:"collection"`
}

// Configuration represents the application configuration file.
//
// Multi-listener support (Issue #1):
//   - If "kafkaListeners" is set in the JSON, each entry defines an
//     independent Kafka consumer (separate topic, group, bootstrap servers).
//   - If "kafkaListeners" is absent or empty, the legacy "kafkaConfig" field
//     is used as a single listener — full backward compatibility.
type Configuration struct {
	Workers         int               `json:"workers"`
	LogFileLocation string            `json:"logFileLocation"`
	Log             bool              `json:"log"`
	KafkaConfig     KafkaConfig       `json:"kafkaConfig"`
	KafkaListeners  []KafkaConfig     `json:"kafkaListeners,omitempty"`
	DbConfig        DBConfig          `json:"dbConfig"`
	SmsConfig       SMSConfig         `json:"smsConfig"`
	SMTPConfig      SMTPConfig        `json:"emailConfig"`
	WebhookConfig   WebhookConfig     `json:"webhookConfig"`
	Templates       map[string]string `json:"templates"`
}

// GetKafkaListeners returns the effective list of Kafka listener configs.
//
// Priority:
//  1. If kafkaListeners is defined and non-empty → use it as-is.
//  2. Otherwise fall back to the legacy kafkaConfig single-listener
//     (backward compatibility with existing configuration files).
func (c *Configuration) GetKafkaListeners() []KafkaConfig {
	if len(c.KafkaListeners) > 0 {
		return c.KafkaListeners
	}
	return []KafkaConfig{c.KafkaConfig}
}

// LoadConfiguration loads App Config from File or Config Server.
func LoadConfiguration() (Configuration, error) {
	var err error
	var appConfiguration Configuration
	if len(ConfigProfile) > 0 {
		fmt.Println("Loading configuration ['" + ConfigProfile + "'] from server.")
		appConfiguration, err = loadConfigFromServer(appConfiguration)
	} else {
		fmt.Println("Loading configuration file.")
		appConfiguration, err = loadConfigFromFile(appConfiguration)
	}
	if err != nil {
		fmt.Println("Error loading configuration. " + err.Error())
		os.Exit(1)
	}
	setLogLevel(LogLevel, &appConfiguration)
	return appConfiguration, nil
}

func loadConfigFromServer(configuration Configuration) (Configuration, error) {
	configFile := ConfigServer + ApplicationName + "-" + ConfigProfile + ".json"
	configFileResponse, err := http.Get(configFile) // nolint:noctx
	if err != nil {
		fmt.Println("Error downloading file [\"" + ConfigProfile + "\" for \"" + ApplicationName + "\"] " + err.Error())
		return configuration, err
	}
	defer configFileResponse.Body.Close()
	byteValue, err := io.ReadAll(configFileResponse.Body)
	if err != nil {
		fmt.Println("Error reading configuration from Config Server " + err.Error())
		return configuration, err
	}
	if er := json.Unmarshal(byteValue, &configuration); er != nil {
		fmt.Println("Error parsing json configuration file ")
		return configuration, er
	}
	return configuration, nil
}

func loadConfigFromFile(configuration Configuration) (Configuration, error) {
	var jsonConfig *os.File
	dir, _ := filepath.Abs("../")
	jsonConfig, err := os.Open(dir + "/configuration.json")
	if err != nil {
		dir, _ = filepath.Abs("./")
		jsonConfig, err = os.Open(dir + "/configuration.json")
		if err != nil {
			fmt.Println("Error reading configuration file " + err.Error())
			return configuration, err
		}
	}
	defer jsonConfig.Close()
	byteValue, err := io.ReadAll(jsonConfig)
	if err != nil {
		fmt.Println("Error reading configuration file " + err.Error())
		return configuration, err
	}
	if er := json.Unmarshal(byteValue, &configuration); er != nil {
		fmt.Println("Error parsing json configuration file ")
		return configuration, er
	}
	return configuration, nil
}

func setLogLevel(logLevel string, cfg *Configuration) {
	if cfg.Log {
		f, err := os.OpenFile(cfg.LogFileLocation, os.O_RDWR|os.O_CREATE|os.O_APPEND, 0600)
		if err != nil {
			log.Fatalf("Error opening log file: %s", err.Error())
		}
		switch strings.ToUpper(logLevel) {
		case TRACE:
			initLog(f, f, f, f, true)
		case INFO:
			initLog(io.Discard, f, f, f, true)
		case WARNING:
			initLog(io.Discard, io.Discard, f, f, true)
		case ERROR:
			initLog(io.Discard, io.Discard, io.Discard, f, true)
		default:
			initLog(io.Discard, io.Discard, io.Discard, io.Discard, false)
			f.Close() // nolint
		}
		return
	}
	initLog(io.Discard, io.Discard, io.Discard, io.Discard, false)
}

// GetTemplate returns the template content for the given templateID.
func (config *Configuration) GetTemplate(templateID string) string {
	return AppConfiguration.Templates[templateID]
}

func initLog(traceHandle io.Writer, infoHandle io.Writer,
	warningHandle io.Writer, errorHandle io.Writer, isFlag bool) {
	flag := 0
	if isFlag {
		flag = log.Ldate | log.Ltime | log.Lshortfile | log.LstdFlags
	}
	Trace = log.New(traceHandle, "TRACE: ", flag)
	Info = log.New(infoHandle, "INFO: ", flag)
	Warning = log.New(warningHandle, "WARNING: ", flag)
	Error = log.New(errorHandle, "ERROR: ", flag)
}