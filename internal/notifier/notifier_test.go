package notifier

import "testing"

func TestSendNotificationSkipsEmptyEndpoint(t *testing.T) {
	if err := SendNotification("", "title", "content"); err != nil {
		t.Fatalf("empty endpoint should return nil, got %v", err)
	}
	if err := SendNotification("   \t\n ", "title", "content"); err != nil {
		t.Fatalf("whitespace endpoint should return nil, got %v", err)
	}
}
