package relay

import "testing"

func TestHubClientNeedsHost(t *testing.T) {
	h := newHub()
	if _, _, refused := h.join("c", Client, &peer{}, 10); refused != CodeHostOffline {
		t.Fatal("client joined a channel without a host")
	}
	if h.size() != 0 {
		t.Fatal("refused client left a channel behind")
	}
}

func TestHubJoinAndReplace(t *testing.T) {
	h := newHub()
	host1, host2, client1, client2 := &peer{}, &peer{}, &peer{}, &peer{}

	if replaced, other, refused := h.join("c", Host, host1, 10); refused != 0 || replaced != nil || other != nil {
		t.Fatal("first host")
	}
	if replaced, other, refused := h.join("c", Client, client1, 10); refused != 0 || replaced != nil || other != host1 {
		t.Fatal("first client")
	}
	if replaced, other, refused := h.join("c", Host, host2, 10); refused != 0 || replaced != host1 || other != client1 {
		t.Fatal("host replaced")
	}
	if replaced, other, refused := h.join("c", Client, client2, 10); refused != 0 || replaced != client1 || other != host2 {
		t.Fatal("client replaced")
	}
	if h.other("c", Client) != host2 || h.other("c", Host) != client2 {
		t.Fatal("other")
	}
}

func TestHubReplacedPeerLeavingKeepsReplacement(t *testing.T) {
	h := newHub()
	host1, host2, client := &peer{}, &peer{}, &peer{}
	h.join("c", Host, host1, 10)
	h.join("c", Client, client, 10)
	h.join("c", Host, host2, 10)

	if _, left := h.leave("c", Host, host1); left {
		t.Fatal("replaced host removed its replacement")
	}
	if h.other("c", Client) != host2 {
		t.Fatal("replacement host is gone")
	}
}

func TestHubLeave(t *testing.T) {
	h := newHub()
	host, client := &peer{}, &peer{}
	h.join("c", Host, host, 10)
	h.join("c", Client, client, 10)

	if other, left := h.leave("c", Client, client); !left || other != host {
		t.Fatal("client leave")
	}
	if h.other("c", Host) != nil || h.size() != 1 {
		t.Fatal("client still on channel, or channel removed")
	}
	h.join("c", Client, client, 10)
	if other, left := h.leave("c", Host, host); !left || other != client {
		t.Fatal("host leave")
	}
	if h.size() != 0 {
		t.Fatal("host leaving kept the channel")
	}
	if _, left := h.leave("c", Client, client); left {
		t.Fatal("client left a removed channel")
	}
}

func TestHubChannelsAreSeparate(t *testing.T) {
	h := newHub()
	a, b := &peer{}, &peer{}
	h.join("a", Host, a, 10)
	h.join("b", Host, b, 10)
	if _, _, refused := h.join("a", Client, &peer{}, 10); refused != 0 || h.other("b", Host) != nil {
		t.Fatal("channels mixed")
	}
}

func TestHubMaxChannels(t *testing.T) {
	h := newHub()
	h.join("a", Host, &peer{}, 2)
	h.join("b", Host, &peer{}, 2)
	if _, _, refused := h.join("c", Host, &peer{}, 2); refused != CodeRateLimited {
		t.Fatalf("3rd channel: refused = %d, want %d", refused, CodeRateLimited)
	}
	if _, _, refused := h.join("a", Host, &peer{}, 2); refused != 0 {
		t.Fatal("replacing a host on an open channel was refused when full")
	}
	if _, _, refused := h.join("a", Client, &peer{}, 2); refused != 0 {
		t.Fatal("client on an open channel was refused when full")
	}
	if h.size() != 2 {
		t.Fatalf("size = %d", h.size())
	}
}
