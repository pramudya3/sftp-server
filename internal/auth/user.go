package auth

import "errors"

// User represents an authenticated SFTP user.
type User struct {
	Username string
	Password string
	Prefix   string // S3 "directory" prefix for this user
}

// Authenticator handles user authentication.
type Authenticator struct {
	users []User
}

// NewAuthenticator creates a new authenticator with a defined set of users.
func NewAuthenticator() *Authenticator {
	// In a real app, this might load from a DB.
	return &Authenticator{
		users: []User{
			{Username: "user-1", Password: "password", Prefix: "user-1"},
			{Username: "user-2", Password: "password", Prefix: "user-2"},
		},
	}
}

// ValidateCredentials checks if the username and password match.
// Returns the User object if successful, or an error.
func (a *Authenticator) ValidateCredentials(username, password string) (*User, error) {
	for _, u := range a.users {
		if u.Username == username && u.Password == password {
			return &u, nil
		}
	}
	return nil, errors.New("invalid credentials")
}
