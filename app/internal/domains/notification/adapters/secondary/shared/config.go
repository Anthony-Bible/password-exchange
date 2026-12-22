package shared

import (
	"log/slog"

	"github.com/Anthony-Bible/password-exchange/app/internal/domains/notification/adapters/secondary/validation"
	"github.com/Anthony-Bible/password-exchange/app/internal/domains/notification/ports/secondary"
	"github.com/Anthony-Bible/password-exchange/app/internal/shared/config"
	"github.com/Anthony-Bible/password-exchange/app/internal/shared/logging"
)

// SharedConfigAdapter provides a shared implementation of the ConfigPort interface
// using the existing PassConfig structure. This eliminates code duplication between
// the email and reminder commands while maintaining consistent configuration behavior.
type SharedConfigAdapter struct {
	config    config.PassConfig
	validator *validation.ConfigValidator
}

// NewSharedConfigAdapter creates a new shared config adapter with the provided configuration.
//
// Parameters:
//   - cfg: The PassConfig containing email and service configuration
//
// Returns:
//   - A ConfigPort implementation using the shared adapter
func NewSharedConfigAdapter(cfg config.PassConfig) secondary.ConfigPort {
	if err := config.ValidateHost(cfg.Host); err != nil {
		logging.Logger.Error("Ignoring invalid host setting", slog.Any("error", err))
	} else if cfg.Host != "" && cfg.ProdHost != "" {
		logging.Logger.Warn("Ignoring phase-keyed configuration keys because the un-phased keys are set",
			slog.Any("ignored_keys", []string{"prodhost"}))
	}
	return &SharedConfigAdapter{
		config:    cfg,
		validator: validation.NewConfigValidator(),
	}
}

// GetEmailTemplate returns the default email template path.
func (c *SharedConfigAdapter) GetEmailTemplate() string {
	return "/templates/email_template.html"
}

// GetServerEmail returns the server email address from configuration.
// Falls back to default if not configured.
func (c *SharedConfigAdapter) GetServerEmail() string {
	if c.config.EmailFrom != "" {
		return c.config.EmailFrom
	}
	return "server@password.exchange"
}

// GetServerName returns the display name for the email server.
func (c *SharedConfigAdapter) GetServerName() string {
	return "Password Exchange"
}

// GetPasswordExchangeURL returns the password exchange service URL.
// Uses `host`, then `prodhost`, then the default. A `host` carrying a scheme is skipped.
func (c *SharedConfigAdapter) GetPasswordExchangeURL() string {
	if c.config.Host != "" && config.ValidateHost(c.config.Host) == nil {
		return "https://" + c.config.Host
	}
	if c.config.ProdHost != "" {
		return "https://" + c.config.ProdHost
	}
	return "https://password.exchange"
}

// GetInitialNotificationSubject returns the subject template for initial notifications.
func (c *SharedConfigAdapter) GetInitialNotificationSubject() string {
	return "Encrypted Message from Password Exchange from %s"
}

// GetReminderNotificationSubject returns the subject template for reminder notifications.
func (c *SharedConfigAdapter) GetReminderNotificationSubject() string {
	return "Reminder: You have an unviewed encrypted message (Reminder #%d)"
}

// GetReminderNotificationBodyTemplate returns the body template for reminder notifications.
func (c *SharedConfigAdapter) GetReminderNotificationBodyTemplate() string {
	return ""
}

// GetReminderEmailTemplate returns the path to the reminder email template.
func (c *SharedConfigAdapter) GetReminderEmailTemplate() string {
	return "/templates/reminder_email_template.html"
}

// GetReminderMessageContent returns the content message for reminder emails.
func (c *SharedConfigAdapter) GetReminderMessageContent() string {
	return "Please check your original email for the secure decrypt link. For security reasons, the decrypt link cannot be included in reminder emails. If you cannot find the original email, please contact the sender to resend the message."
}

// Validation methods

// ValidatePasswordExchangeURL validates the password exchange URL configuration.
func (c *SharedConfigAdapter) ValidatePasswordExchangeURL() error {
	if c.config.Host != "" {
		if err := config.ValidateHost(c.config.Host); err != nil {
			return err
		}
		return c.validator.ValidatePasswordExchangeURL(c.config.Host)
	}
	return c.validator.ValidatePasswordExchangeURL(c.config.ProdHost)
}

// ValidateServerEmail validates the server email address configuration.
func (c *SharedConfigAdapter) ValidateServerEmail() error {
	return c.validator.ValidateServerEmail(c.config.EmailFrom)
}

// ValidateTemplateFormats validates all template strings for proper formatting.
func (c *SharedConfigAdapter) ValidateTemplateFormats() error {
	return c.validator.ValidateTemplateFormats(
		c.GetInitialNotificationSubject(),
		c.GetReminderNotificationSubject(),
	)
}
