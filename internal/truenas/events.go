package truenas

// handleNotification receives JSON-RPC notifications (messages without an
// id), such as events from subscriptions. They are ignored for now.
func (c *Client) handleNotification(data []byte) { _ = data }
