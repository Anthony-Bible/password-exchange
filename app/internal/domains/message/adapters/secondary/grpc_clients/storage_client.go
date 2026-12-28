package grpc_clients

import (
	"context"
	"fmt"
	"time"

	"github.com/Anthony-Bible/password-exchange/app/internal/domains/message/domain"
	"github.com/Anthony-Bible/password-exchange/app/internal/shared/logging"
	db "github.com/Anthony-Bible/password-exchange/app/pkg/pb/database"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
)

// StorageClient implements the StorageServicePort using gRPC
type StorageClient struct {
	client       db.DbServiceClient
	healthClient grpc_health_v1.HealthClient
	conn         *grpc.ClientConn
}

// NewStorageClient creates a new storage gRPC client
func NewStorageClient(endpoint string) (*StorageClient, error) {
	conn, err := grpc.Dial(endpoint, grpc.WithInsecure())
	if err != nil {
		logging.Error().Err(err).Str("endpoint", endpoint).Msg("Failed to connect to storage service")
		return nil, fmt.Errorf("failed to connect to storage service: %w", err)
	}

	return &StorageClient{
		client:       db.NewDbServiceClient(conn),
		healthClient: grpc_health_v1.NewHealthClient(conn),
		conn:         conn,
	}, nil
}

func translateStorageError(action string, err error) error {
	if st, ok := status.FromError(err); ok && st.Code() == codes.InvalidArgument {
		return fmt.Errorf("%s: %w: %w", action, domain.ErrInvalidStorageInput, err)
	}
	return fmt.Errorf("%s: %w", action, err)
}

// StoreMessage stores an encrypted message
func (c *StorageClient) StoreMessage(ctx context.Context, req domain.MessageStorageRequest) error {
	grpcReq := &db.InsertRequest{
		Uuid:              req.MessageID,
		Content:           req.Content,
		Passphrase:        req.Passphrase,
		MaxViewCount:      int32(req.MaxViewCount),
		RecipientEmail:    req.RecipientEmail,
		IsClientEncrypted: req.IsClientEncrypted,
	}
	if req.ExpiresAt != nil {
		grpcReq.ExpiresAt = req.ExpiresAt.UTC().Format(time.RFC3339)
	}

	_, err := c.client.Insert(ctx, grpcReq)
	if err != nil {
		logging.Error().Err(err).Str("messageId", req.MessageID).Msg("Failed to store message")
		return translateStorageError("failed to store message", err)
	}

	logging.Debug().Str("messageId", req.MessageID).Int("maxViewCount", req.MaxViewCount).Msg("Stored message successfully")
	return nil
}

// parseExpiresAt parses an RFC3339 timestamp string into a *time.Time, returning nil on empty or error.
func parseExpiresAt(s string) *time.Time {
	if s == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		logging.Warn().
			Err(err).
			Str("value", s).
			Msg("Failed to parse expires_at timestamp from storage response; treating as no expiry")
		return nil
	}
	return &t
}

// RetrieveMessage retrieves a stored message by ID
func (c *StorageClient) RetrieveMessage(
	ctx context.Context,
	req domain.MessageRetrievalStorageRequest,
) (*domain.MessageStorageResponse, error) {
	grpcReq := &db.SelectRequest{
		Uuid: req.MessageID,
	}

	resp, err := c.client.Select(ctx, grpcReq)
	if err != nil {
		logging.Error().Err(err).Str("messageId", req.MessageID).Msg("Failed to retrieve message")
		return nil, translateStorageError("failed to retrieve message", err)
	}

	hasPassphrase := resp.GetPassphrase() != ""

	response := &domain.MessageStorageResponse{
		MessageID:         req.MessageID,
		EncryptedContent:  resp.GetContent(),
		IsClientEncrypted: resp.GetIsClientEncrypted(),
		HashedPassphrase:  resp.GetPassphrase(),
		HasPassphrase:     hasPassphrase,
		ViewCount:         int(resp.GetViewCount()),
		MaxViewCount:      int(resp.GetMaxViewCount()),
		ExpiresAt:         parseExpiresAt(resp.GetExpiresAt()),
	}

	logging.Debug().
		Str("messageId", req.MessageID).
		Bool("hasPassphrase", hasPassphrase).
		Msg("Retrieved message successfully")
	return response, nil
}

// GetMessage retrieves a message by its unique ID without incrementing view count
func (c *StorageClient) GetMessage(
	ctx context.Context,
	req domain.MessageRetrievalStorageRequest,
) (*domain.MessageStorageResponse, error) {
	grpcReq := &db.SelectRequest{
		Uuid: req.MessageID,
	}

	resp, err := c.client.GetMessage(ctx, grpcReq)
	if err != nil {
		logging.Error().
			Err(err).
			Str("messageId", req.MessageID).
			Msg("Failed to retrieve message without incrementing view count")
		return nil, translateStorageError("failed to retrieve message without incrementing view count", err)
	}

	hasPassphrase := resp.GetPassphrase() != ""

	response := &domain.MessageStorageResponse{
		MessageID:         req.MessageID,
		EncryptedContent:  resp.GetContent(),
		IsClientEncrypted: resp.GetIsClientEncrypted(),
		HashedPassphrase:  resp.GetPassphrase(),
		HasPassphrase:     hasPassphrase,
		ViewCount:         int(resp.GetViewCount()),
		MaxViewCount:      int(resp.GetMaxViewCount()),
		ExpiresAt:         parseExpiresAt(resp.GetExpiresAt()),
	}

	logging.Debug().
		Str("messageId", req.MessageID).
		Bool("hasPassphrase", hasPassphrase).
		Msg("Retrieved message without incrementing view count successfully")
	return response, nil
}

// HealthCheck queries the storage service's standard gRPC health endpoint
// and returns nil only when the overall service reports SERVING. The storage
// server flips its status based on real database connectivity, so a NOT_SERVING
// response here means /readyz should fail the pod off the load balancer.
func (c *StorageClient) HealthCheck(ctx context.Context) error {
	return checkServing(ctx, c.healthClient, "storage")
}

// NewUploadStateAdapter returns an UploadStateGRPCAdapter backed by the same
// underlying DbServiceClient as this StorageClient. Callers that already hold
// a StorageClient can obtain an upload-state adapter without opening a second
// connection to the database service.
func (c *StorageClient) NewUploadStateAdapter() *UploadStateGRPCAdapter {
	return NewUploadStateGRPCAdapter(c.client)
}

// Close closes the gRPC connection
func (c *StorageClient) Close() error {
	if c.conn != nil {
		return c.conn.Close()
	}
	return nil
}
