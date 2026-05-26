package images

import (
	"fmt"
	"strings"
)

func IsDigestPinned(ref string) bool {
	return strings.Contains(ref, "@sha256:")
}

func SplitDigest(ref string) (repository string, digest string, ok bool) {
	parts := strings.SplitN(ref, "@", 2)
	if len(parts) != 2 || !strings.HasPrefix(parts[1], "sha256:") {
		return "", "", false
	}
	return parts[0], parts[1], true
}

func ValidateDigestRef(ref string) error {
	_, digest, ok := SplitDigest(ref)
	if !ok {
		return fmt.Errorf("image reference must be digest-pinned with @sha256: %s", ref)
	}
	if len(strings.TrimPrefix(digest, "sha256:")) != 64 {
		return fmt.Errorf("sha256 digest must contain 64 hex characters: %s", digest)
	}
	return nil
}

func DigestOnly(ref string) string {
	_, digest, ok := SplitDigest(ref)
	if !ok {
		return ""
	}
	return digest
}
