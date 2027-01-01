package inside

// ClientMenu asks for the menu of a channel, for the client who is signed in.
type ClientMenu struct {
	Token    string `json:"token"`
	Menu     string `json:"menu"`
	Language string `json:"language"`
}
