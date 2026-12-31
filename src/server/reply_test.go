package server

import (
	"errors"
	"testing"

	"github.com/devlikeapro/gows/storage"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestReplyTargetError(t *testing.T) {
	require.Equal(t, codes.NotFound, status.Code(replyTargetError(storage.ErrNotFound)))
	require.Equal(t, codes.FailedPrecondition, status.Code(replyTargetError(storage.ErrStorageDisabled)))
	err := errors.New("storage unavailable")
	require.ErrorIs(t, replyTargetError(err), err)
}
