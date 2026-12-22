package config

var AppConfig PassConfig

// EmailConfig holds all email-related settings.
// DefaultDBMaxOpenConns is the database pool size used when
// PASSWORDEXCHANGE_DBMAXOPENCONNS is unset. The Postgres instance is shared
// with sre-bible (~19 usable connections), so it stays small (#568).
const DefaultDBMaxOpenConns = 2

type EmailConfig struct {
	Templates EmailTemplates `mapstructure:"templates"`
	Subjects  EmailSubjects  `mapstructure:"subjects"`
	Body      EmailBody      `mapstructure:"body"`
	Sender    EmailSender    `mapstructure:"sender"`
	URL       string         `mapstructure:"url"`
}

// EmailTemplates defines paths or inline content for email templates.
type EmailTemplates struct {
	Initial  string `mapstructure:"initial"`
	Reminder string `mapstructure:"reminder"`
}

// EmailSubjects defines the subject lines for different emails.
type EmailSubjects struct {
	Initial  string `mapstructure:"initial"`
	Reminder string `mapstructure:"reminder"`
}

// EmailBody defines the body content for different emails.
type EmailBody struct {
	Initial  string `mapstructure:"initial"`
	Reminder string `mapstructure:"reminder"`
}

// EmailSender defines the sender's details.
type EmailSender struct {
	Email string `mapstructure:"email"`
	Name  string `mapstructure:"name"`
}

// Config represents the complete application configuration.
//
// Database connection settings live on the flat PassConfig.Db* fields
// (consumed by cmd/database and cmd/reminder). There is intentionally no
// structured `database:` block: a previous Config.Database field was loaded by
// viper but never read, so any `database:` YAML or PASSWORDEXCHANGE_DATABASE_*
// env var was silently dropped. It was removed rather than wired up to avoid
// that invisible-misconfiguration trap.
type Config struct {
	PassConfig `mapstructure:",squash"`
	Reminder   ReminderConfig `mapstructure:"reminder"`
	Email      EmailConfig    `mapstructure:"email"`
}

// ReminderConfig contains configuration for the reminder email system
type ReminderConfig struct {
	Enabled          bool `mapstructure:"enabled" default:"true"`
	CheckAfterHours  int  `mapstructure:"checkafterhours" default:"24"`  // Default: 24
	MaxReminders     int  `mapstructure:"maxreminders" default:"3"`      // Default: 3
	ReminderInterval int  `mapstructure:"reminderinterval" default:"24"` // Default: 24 hours
}

// NewReminderConfig creates a new ReminderConfig with proper default values
func NewReminderConfig() ReminderConfig {
	return ReminderConfig{
		Enabled:          true,
		CheckAfterHours:  24,
		MaxReminders:     3,
		ReminderInterval: 24,
	}
}

// WithDefaults applies default values to zero-value fields and ensures valid ranges
func (r *ReminderConfig) WithDefaults() {
	// Apply defaults for zero values
	if r.CheckAfterHours == 0 {
		r.CheckAfterHours = 24
	}
	if r.MaxReminders == 0 {
		r.MaxReminders = 3
	}
	if r.ReminderInterval == 0 {
		r.ReminderInterval = 24
	}

	// Ensure values are within valid ranges, apply defaults if out of range
	if r.CheckAfterHours < 1 || r.CheckAfterHours > 8760 {
		r.CheckAfterHours = 24
	}
	if r.MaxReminders < 1 || r.MaxReminders > 10 {
		r.MaxReminders = 3
	}
	if r.ReminderInterval < 1 || r.ReminderInterval > 720 {
		r.ReminderInterval = 24
	}
}

type PassConfig struct {
	EmailHost string `mapstructure:"emailhost"`
	EmailUser string `mapstructure:"emailuser"`
	EmailPass string `mapstructure:"emailpass"`
	EmailFrom string `mapstructure:"emailfrom"`
	RabHost   string `mapstructure:"rabhost"`
	RabUser   string `mapstructure:"rabuser"`
	RabPass   string `mapstructure:"rabpass"`
	RabQName  string `mapstructure:"rabqname"`
	DbDriver  string `mapstructure:"dbdriver"`
	DbHost    string `mapstructure:"dbhost"`
	DbUser    string `mapstructure:"dbuser"`
	DbPass    string `mapstructure:"dbpass"`
	DbName    string `mapstructure:"dbname"`
	// EncryptionService is the encryption service address; ":50051" is added if it has no port.
	EncryptionService string `mapstructure:"encryptionservice"`
	// DatabaseService is the database service address, used as given.
	DatabaseService string `mapstructure:"databaseservice"`
	// Host is the bare public hostname of the site, without a scheme.
	Host string `mapstructure:"host"`

	// The phase-keyed fields below are only used when the un-phased ones are
	// unset, and go away once existing deployments have moved (#621).
	// The web service uses ProdHost and DevHost verbatim as a whole base URL
	// ("https://host/"), so their values must not be copied into Host as is.

	// Deprecated: use Host.
	ProdHost string `mapstructure:"prodhost"`
	// Deprecated: use Host.
	DevHost string `mapstructure:"devhost"`
	// Deprecated: use EncryptionService.
	EncryptionProdService string `mapstructure:"encryptionprodservice"`
	// Deprecated: use DatabaseService.
	DatabaseProdService string `mapstructure:"databaseprodservice"`
	// Deprecated: use EncryptionService.
	EncryptionDevService string `mapstructure:"encryptiondevservice"`
	// Deprecated: use DatabaseService.
	DatabaseDevService     string `mapstructure:"databasedevservice"`
	Loglevel               string `mapstructure:"loglevel"`
	RunningEnvironment     string `mapstructure:"runningenvironment"`
	TurnstileSecret        string `mapstructure:"turnstile_secret"`
	DefaultMaxViewCount    int    `mapstructure:"defaultmaxviewcount"`
	FileUploadMaxSize      int64  `mapstructure:"fileuploadmaxsize"`
	ObjectStorageEndpoint  string `mapstructure:"objectstorageendpoint"`
	ObjectStorageAccessKey string `mapstructure:"objectstorageaccesskey"`
	ObjectStorageSecretKey string `mapstructure:"objectstoragesecretkey"`
	ObjectStorageBucket    string `mapstructure:"objectstoragebucket"`
	ObjectStorageUseSSL    bool   `mapstructure:"objectstorageusessl"`
	AutoMigrate            bool   `mapstructure:"automigrate"`
	DbPort                 int    `mapstructure:"dbport"`
	DbMaxOpenConns         int    `mapstructure:"dbmaxopenconns"`
	EmailPort              int    `mapstructure:"emailport"`
	RabPort                int    `mapstructure:"rabport"`
	DbSSLMode              string `mapstructure:"dbsslmode"`
}
