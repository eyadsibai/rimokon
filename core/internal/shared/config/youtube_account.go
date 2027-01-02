package config

// Guest is youtube_account's word for no account.
const Guest = "guest"

// AccountWords is a youtube_account as a person is told it.
func AccountWords(account string) string {
	if account == Guest {
		return `"Watch as guest"`
	}
	return "account " + account
}
