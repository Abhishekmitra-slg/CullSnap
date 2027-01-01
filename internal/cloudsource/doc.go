// Package cloudsource reads albums from cloud services into a local mirror: the
// interface of a source, the sign-in (OAuth2 with PKCE), the store for its tokens
// (the system keychain, else an encrypted file) and the mirror with its size limit.
package cloudsource
