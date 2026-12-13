// Package ldap implements LDAP / Active Directory bind authentication,
// connectivity diagnostics, and user/group directory synchronization via go-ldap/ldap/v3.
package ldap

import (
	"crypto/tls"
	"fmt"
	"strings"

	goldap "github.com/go-ldap/ldap/v3"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/federation/api"
)

type DirectoryUser struct {
	DN         string
	Username   string
	Email      string
	Name       string
	Department string
	Groups     []string
}

type DirectoryGroup struct {
	DN        string
	Name      string
	MemberDNs []string
}

type SyncSnapshot struct {
	Users  []DirectoryUser
	Groups []DirectoryGroup
}

func dial(p api.Provider) (*goldap.Conn, error) {
	url := strings.TrimSpace(p.LDAPURL)
	if url == "" {
		return nil, fmt.Errorf("%w: ldapUrl is required", api.ErrInvalidInput)
	}
	conn, err := goldap.DialURL(url)
	if err != nil {
		return nil, fmt.Errorf("ldap dial failed: %w", err)
	}
	if p.LDAPUseTLS && strings.HasPrefix(strings.ToLower(url), "ldap://") {
		if err := conn.StartTLS(&tls.Config{MinVersion: tls.VersionTLS12}); err != nil {
			_ = conn.Close() // best-effort close connection after StartTLS failure
			return nil, fmt.Errorf("ldap StartTLS failed: %w", err)
		}
	}
	return conn, nil
}

func bindService(conn *goldap.Conn, p api.Provider) error {
	if strings.TrimSpace(p.LDAPBindDN) == "" {
		return conn.UnauthenticatedBind("")
	}
	return conn.Bind(p.LDAPBindDN, p.LDAPBindPassword)
}

func TestConnection(p api.Provider) (int, error) {
	conn, err := dial(p)
	if err != nil {
		return 0, err
	}
	defer func() { _ = conn.Close() }() // best-effort close LDAP connection on exit
	if err := bindService(conn, p); err != nil {
		return 0, fmt.Errorf("ldap bind failed: %w", err)
	}
	filter := strings.TrimSpace(p.LDAPUserFilter)
	if filter == "" {
		filter = "(objectClass=person)"
	}
	filter = strings.ReplaceAll(filter, "%s", "*")
	sr, err := conn.Search(goldap.NewSearchRequest(
		p.LDAPBaseDN,
		goldap.ScopeWholeSubtree, goldap.NeverDerefAliases, 5, 10, false,
		filter, []string{"dn", "mail", "cn"}, nil,
	))
	if err != nil {
		return 0, fmt.Errorf("ldap search probe failed: %w", err)
	}
	return len(sr.Entries), nil
}

func Authenticate(p api.Provider, username, password string) (DirectoryUser, error) {
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		return DirectoryUser{}, fmt.Errorf("%w: username and password are required", api.ErrInvalidInput)
	}
	conn, err := dial(p)
	if err != nil {
		return DirectoryUser{}, err
	}
	defer func() { _ = conn.Close() }() // best-effort close LDAP connection on exit
	if err := bindService(conn, p); err != nil {
		return DirectoryUser{}, fmt.Errorf("ldap service bind failed: %w", err)
	}

	userFilter := strings.TrimSpace(p.LDAPUserFilter)
	escaped := goldap.EscapeFilter(username)
	if userFilter == "" {
		userFilter = fmt.Sprintf("(|(uid=%s)(mail=%s)(sAMAccountName=%s)(userPrincipalName=%s))", escaped, escaped, escaped, escaped)
	} else if strings.Contains(userFilter, "%s") {
		userFilter = strings.ReplaceAll(userFilter, "%s", escaped)
	}

	sr, err := conn.Search(goldap.NewSearchRequest(
		p.LDAPBaseDN,
		goldap.ScopeWholeSubtree, goldap.NeverDerefAliases, 2, 10, false,
		userFilter,
		[]string{"dn", "uid", "sAMAccountName", "mail", "cn", "displayName", "department", "memberOf"},
		nil,
	))
	if err != nil || len(sr.Entries) != 1 {
		return DirectoryUser{}, api.ErrUnauthorized
	}
	entry := sr.Entries[0]
	if err := conn.Bind(entry.DN, password); err != nil {
		return DirectoryUser{}, api.ErrUnauthorized
	}
	return entryToUser(entry), nil
}

func FetchDirectory(p api.Provider) (SyncSnapshot, error) {
	conn, err := dial(p)
	if err != nil {
		return SyncSnapshot{}, err
	}
	defer func() { _ = conn.Close() }() // best-effort close LDAP connection on exit
	if err := bindService(conn, p); err != nil {
		return SyncSnapshot{}, fmt.Errorf("ldap bind failed: %w", err)
	}

	userFilter := strings.TrimSpace(p.LDAPUserFilter)
	if userFilter == "" {
		userFilter = "(&(objectClass=person)(mail=*))"
	} else {
		userFilter = strings.ReplaceAll(userFilter, "%s", "*")
	}
	usrRes, err := conn.SearchWithPaging(goldap.NewSearchRequest(
		p.LDAPBaseDN,
		goldap.ScopeWholeSubtree, goldap.NeverDerefAliases, 0, 30, false,
		userFilter,
		[]string{"dn", "uid", "sAMAccountName", "mail", "cn", "displayName", "department", "memberOf"},
		nil,
	), 200)
	if err != nil {
		return SyncSnapshot{}, fmt.Errorf("ldap user search failed: %w", err)
	}
	var snap SyncSnapshot
	for _, e := range usrRes.Entries {
		u := entryToUser(e)
		if u.Email != "" {
			snap.Users = append(snap.Users, u)
		}
	}

	groupFilter := strings.TrimSpace(p.LDAPGroupFilter)
	if groupFilter == "" {
		groupFilter = "(|(objectClass=groupOfNames)(objectClass=group)(objectClass=posixGroup))"
	}
	grpRes, err := conn.SearchWithPaging(goldap.NewSearchRequest(
		p.LDAPBaseDN,
		goldap.ScopeWholeSubtree, goldap.NeverDerefAliases, 0, 30, false,
		groupFilter,
		[]string{"dn", "cn", "member", "uniqueMember"},
		nil,
	), 200)
	if err == nil {
		for _, g := range grpRes.Entries {
			name := strings.TrimSpace(g.GetAttributeValue("cn"))
			if name == "" {
				continue
			}
			members := append([]string(nil), g.GetAttributeValues("member")...)
			members = append(members, g.GetAttributeValues("uniqueMember")...)
			snap.Groups = append(snap.Groups, DirectoryGroup{
				DN:        g.DN,
				Name:      name,
				MemberDNs: members,
			})
		}
	}
	return snap, nil
}

func entryToUser(e *goldap.Entry) DirectoryUser {
	email := strings.ToLower(strings.TrimSpace(e.GetAttributeValue("mail")))
	username := strings.TrimSpace(e.GetAttributeValue("uid"))
	if username == "" {
		username = strings.TrimSpace(e.GetAttributeValue("sAMAccountName"))
	}
	name := strings.TrimSpace(e.GetAttributeValue("displayName"))
	if name == "" {
		name = strings.TrimSpace(e.GetAttributeValue("cn"))
	}
	return DirectoryUser{
		DN:         e.DN,
		Username:   username,
		Email:      email,
		Name:       name,
		Department: strings.TrimSpace(e.GetAttributeValue("department")),
		Groups:     e.GetAttributeValues("memberOf"),
	}
}
