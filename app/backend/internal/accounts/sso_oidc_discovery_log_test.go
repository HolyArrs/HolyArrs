package accounts

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/outbound"
)

func TestLogOIDCDiscoveryFailureNamesCause(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)
	now := time.Now()
	oidcDiscoveryLog.last = time.Time{}
	logOIDCDiscoveryFailure(now, fmt.Errorf("dial: %w", outbound.ErrAddressRefused))
	if !strings.Contains(buf.String(), "HOLYARRS_OIDC_ALLOW_LOCAL_NETWORK") {
		t.Fatalf("private-address hint missing: %q", buf.String())
	}
	buf.Reset()
	logOIDCDiscoveryFailure(now.Add(time.Second), errors.New("boom"))
	if buf.Len() != 0 {
		t.Fatalf("second line inside a minute: %q", buf.String())
	}
	logOIDCDiscoveryFailure(now.Add(2*time.Minute), errors.New("boom"))
	if !strings.Contains(buf.String(), "could not reach the provider: boom") {
		t.Fatalf("generic cause missing: %q", buf.String())
	}
}
