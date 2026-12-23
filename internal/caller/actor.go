package caller

import "strings"

// Who does something in a browser or a phone is an actor: agent:<slug>, or a
// person as user:<handle>. User alone is a person Nexus can't tell apart.
const User = "user"

// Person is a person as an actor, by their handle.
func Person(handle string) string {
	if handle == "" {
		return User
	}
	return User + ":" + handle
}

// IsPerson tells whether an actor is a person.
func IsPerson(actor string) bool { return actor == User || strings.HasPrefix(actor, User+":") }

// Named is how an agent is told of an actor: by its handle.
func Named(actor string) string {
	if actor == User {
		return "the owner"
	}
	_, handle, _ := strings.Cut(actor, ":")
	return handle
}
