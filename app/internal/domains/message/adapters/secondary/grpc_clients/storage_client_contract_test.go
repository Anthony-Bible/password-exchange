package grpc_clients

import (
	"context"
	"errors"
	"testing"

	"github.com/Anthony-Bible/password-exchange/app/internal/domains/message/domain"
	database "github.com/Anthony-Bible/password-exchange/app/pkg/pb/database"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

type storageDBStub struct {
	stubDBClientForUpload
	insertReq  *database.InsertRequest
	selectResp *database.SelectResponse
	insertErr  error
	selectErr  error
	getErr     error
}

func (s *storageDBStub) Insert(
	_ context.Context,
	req *database.InsertRequest,
	_ ...grpc.CallOption,
) (*emptypb.Empty, error) {
	s.insertReq = req
	if s.insertErr != nil {
		return nil, s.insertErr
	}
	return &emptypb.Empty{}, nil
}

func (s *storageDBStub) Select(
	_ context.Context,
	_ *database.SelectRequest,
	_ ...grpc.CallOption,
) (*database.SelectResponse, error) {
	if s.selectErr != nil {
		return nil, s.selectErr
	}
	return s.selectResp, nil
}

func (s *storageDBStub) GetMessage(
	_ context.Context,
	_ *database.SelectRequest,
	_ ...grpc.CallOption,
) (*database.SelectResponse, error) {
	if s.getErr != nil {
		return nil, s.getErr
	}
	return s.selectResp, nil
}

func TestStorageClient_StoreMessage_PassesClientEncryptedFlagToProto(t *testing.T) {
	t.Parallel()

	stub := &storageDBStub{}
	client := &StorageClient{client: stub}

	req := domain.MessageStorageRequest{
		MessageID:         "msg-1",
		Content:           "ciphertext",
		IsClientEncrypted: true,
	}

	err := client.StoreMessage(context.Background(), req)
	if err != nil {
		t.Fatalf("StoreMessage returned error: %v", err)
	}

	if stub.insertReq == nil {
		t.Fatal("expected Insert to be called")
	}
	if !stub.insertReq.IsClientEncrypted {
		t.Fatal("expected IsClientEncrypted=true in proto request")
	}
}

func TestStorageClient_RetrieveMessage_MapsClientEncryptedFlagFromProto(t *testing.T) {
	t.Parallel()

	stub := &storageDBStub{
		selectResp: &database.SelectResponse{
			Uuid:              "msg-1",
			Content:           "ciphertext",
			IsClientEncrypted: true,
		},
	}

	client := &StorageClient{client: stub}
	got, err := client.RetrieveMessage(context.Background(), domain.MessageRetrievalStorageRequest{MessageID: "msg-1"})
	if err != nil {
		t.Fatalf("RetrieveMessage returned error: %v", err)
	}
	if !got.IsClientEncrypted {
		t.Fatal("expected IsClientEncrypted=true in storage response contract")
	}
}

func TestStorageClient_TranslatesInvalidArgumentToErrInvalidStorageInput(t *testing.T) {
	t.Parallel()

	invalidArgErr := status.Error(codes.InvalidArgument, "uniqueid exceeds max length")
	internalErr := status.Error(codes.Internal, "db unavailable")

	cases := []struct {
		name string
		call func(c *StorageClient) error
		want bool
	}{
		{
			name: "StoreMessage InvalidArgument",
			call: func(c *StorageClient) error {
				return c.StoreMessage(context.Background(), domain.MessageStorageRequest{MessageID: "m", Content: "c"})
			},
			want: true,
		},
		{
			name: "RetrieveMessage InvalidArgument",
			call: func(c *StorageClient) error {
				_, err := c.RetrieveMessage(context.Background(), domain.MessageRetrievalStorageRequest{MessageID: "m"})
				return err
			},
			want: true,
		},
		{
			name: "GetMessage InvalidArgument",
			call: func(c *StorageClient) error {
				_, err := c.GetMessage(context.Background(), domain.MessageRetrievalStorageRequest{MessageID: "m"})
				return err
			},
			want: true,
		},
		{
			name: "StoreMessage Internal",
			call: func(c *StorageClient) error {
				return c.StoreMessage(context.Background(), domain.MessageStorageRequest{MessageID: "m", Content: "c"})
			},
			want: false,
		},
		{
			name: "RetrieveMessage Internal",
			call: func(c *StorageClient) error {
				_, err := c.RetrieveMessage(context.Background(), domain.MessageRetrievalStorageRequest{MessageID: "m"})
				return err
			},
			want: false,
		},
		{
			name: "GetMessage Internal",
			call: func(c *StorageClient) error {
				_, err := c.GetMessage(context.Background(), domain.MessageRetrievalStorageRequest{MessageID: "m"})
				return err
			},
			want: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rpcErr := internalErr
			if tc.want {
				rpcErr = invalidArgErr
			}
			stub := &storageDBStub{insertErr: rpcErr, selectErr: rpcErr, getErr: rpcErr}
			client := &StorageClient{client: stub}

			err := tc.call(client)
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			if got := errors.Is(err, domain.ErrInvalidStorageInput); got != tc.want {
				t.Fatalf("errors.Is(err, ErrInvalidStorageInput) = %v, want %v (err=%v)", got, tc.want, err)
			}
			wantCode := codes.Internal
			if tc.want {
				wantCode = codes.InvalidArgument
			}
			if st, ok := status.FromError(errors.Unwrap(errors.Unwrap(err))); !ok || st.Code() != wantCode {
				// Fallback: verify status code is still reachable anywhere in unwrap chain.
				var found bool
				for cur := err; cur != nil; cur = errors.Unwrap(cur) {
					if s, ok := status.FromError(cur); ok && s.Code() == wantCode {
						found = true
						break
					}
				}
				if !found {
					t.Fatalf("expected underlying gRPC code %v to remain inspectable, err=%v", wantCode, err)
				}
			}
		})
	}
}
