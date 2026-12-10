package types

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// supportedDNSRecordTypes is the set ValidateDNSRecordType accepts, with the
// name each number has in the docs.
var supportedDNSRecordTypes = []struct {
	number uint32
	name   string
}{
	{DNSRecordTypeA, "A"},
	{DNSRecordTypeNS, "NS"},
	{DNSRecordTypeCNAME, "CNAME"},
	{DNSRecordTypeMX, "MX"},
	{DNSRecordTypeTXT, "TXT"},
	{DNSRecordTypeAAAA, "AAAA"},
	{DNSRecordTypeSRV, "SRV"},
	{DNSRecordTypeEpixNet, "EpixNet"},
}

// The comment on DNSRecord.record_type is what integrators read. It has to
// give the numbers the chain uses, in the proto file and in the code
// generated from it. It once said 2=AAAA, and 2 is NS.
func TestDNSRecordTypeComment_MatchesTheSupportedTypes(t *testing.T) {
	require.Len(t, supportedDNSRecordTypes, len(validDNSRecordTypes))
	for _, rt := range supportedDNSRecordTypes {
		require.NoError(t, ValidateDNSRecordType(rt.number), rt.name)
	}

	for _, path := range []string{
		"../../../proto/xid/v1/xid.proto",
		"xid.pb.go",
		"../../../api/xid/v1/xid.pulsar.go",
	} {
		bz, err := os.ReadFile(path)
		require.NoError(t, err)
		src := string(bz)

		// the comment lines right above the field
		start := strings.Index(src, "// record_type is the DNS record type")
		require.GreaterOrEqual(t, start, 0, path)
		var comment string
		for _, line := range strings.Split(src[start:], "\n") {
			line = strings.TrimSpace(line)
			if !strings.HasPrefix(line, "//") {
				break
			}
			comment += line + "\n"
		}

		for _, rt := range supportedDNSRecordTypes {
			require.Contains(t, comment, fmt.Sprintf("%d=%s", rt.number, rt.name), path)
		}
		require.Equal(t, len(supportedDNSRecordTypes), strings.Count(comment, "="), "%s lists other types too: %s", path, comment)
	}
}
