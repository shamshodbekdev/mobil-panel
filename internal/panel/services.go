package panel

import (
	"encoding/base64"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/shamshodbekdev/mobil-panel/internal/ispmgr"
	"github.com/shamshodbekdev/mobil-panel/internal/platform/httpx"
)

// ------------------------------------------------------------------ databases

// Database is a customer database.
type Database struct {
	Name    string  `json:"name"`
	Server  string  `json:"server"`
	SizeMB  float64 `json:"size_mb"`
	Users   int64   `json:"users"`
	Version string  `json:"version"`
	Host    string  `json:"host"`
}

func (s *Server) databases(r *http.Request, user string) ([]Database, map[string]string, error) {
	rows, err := s.ISP.List(r.Context(), "db", user, nil)
	if err != nil {
		return nil, nil, ispError(err)
	}
	out := make([]Database, 0, len(rows))
	pairs := map[string]string{}
	for _, row := range rows {
		out = append(out, Database{
			Name: row["name"], Server: row["server"], SizeMB: row.Float("size"),
			Users: row.Int("user_count"), Version: row["version"], Host: row["server_host"],
		})
		pairs[row["name"]] = row["pair"]
	}
	return out, pairs, nil
}

func (s *Server) dbList(w http.ResponseWriter, r *http.Request) error {
	a := account(r.Context())
	list, _, err := s.databases(r, a.PanelUser)
	if err != nil {
		return err
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": list})
	return nil
}

// prefixed returns name with the panel user's prefix, as ISPmanager names them.
func prefixed(user, name string) string {
	if strings.HasPrefix(name, user+"_") {
		return name
	}
	return user + "_" + name
}

func (s *Server) dbCreate(w http.ResponseWriter, r *http.Request) error {
	a, err := writable(r)
	if err != nil {
		return err
	}
	var in struct {
		Name     string `json:"name"`
		User     string `json:"user"`
		Password string `json:"password"`
		Server   string `json:"server"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	problems := map[string]string{}
	in.Name = strings.ToLower(strings.TrimSpace(in.Name))
	if !dbNameRE.MatchString(in.Name) {
		problems["name"] = "use lower-case letters, digits and _"
	}
	if in.User == "" {
		in.User = in.Name
	}
	in.User = strings.ToLower(strings.TrimSpace(in.User))
	if !dbNameRE.MatchString(in.User) {
		problems["user"] = "use lower-case letters, digits and _"
	}
	if msg, ok := strongPassword(in.Password); !ok {
		problems["password"] = msg
	}
	switch in.Server {
	case "", "MySQL":
		in.Server = "MySQL"
	case "PostgreSQL":
	default:
		problems["server"] = "choose MySQL or PostgreSQL"
	}
	name, user := prefixed(a.PanelUser, in.Name), prefixed(a.PanelUser, in.User)
	if len(name) > 64 || len(user) > 32 {
		problems["name"] = "is too long"
	}
	if len(problems) > 0 {
		return httpx.Validation(problems)
	}
	v := url.Values{
		"name": {name}, "username": {user}, "password": {in.Password}, "confirm": {in.Password},
		"server": {in.Server}, "charset": {"utf8mb4"},
	}
	if in.Server == "PostgreSQL" {
		v.Set("charset", "UTF8")
	}
	if err := s.record(r, "db.create", name, ispError(s.ISP.Do(r.Context(), "db.edit", a.PanelUser, v))); err != nil {
		return err
	}
	httpx.JSON(w, http.StatusCreated, map[string]string{"name": name, "user": user, "server": in.Server, "host": "localhost"})
	return nil
}

func (s *Server) dbPair(r *http.Request, user string) (string, string, error) {
	name := r.PathValue("db")
	_, pairs, err := s.databases(r, user)
	if err != nil {
		return "", "", err
	}
	pair, ok := pairs[name]
	if !ok {
		return "", "", httpx.NewError(http.StatusNotFound, "not_found", "Database not found.")
	}
	return name, pair, nil
}

func (s *Server) dbDelete(w http.ResponseWriter, r *http.Request) error {
	a, err := writable(r)
	if err != nil {
		return err
	}
	name, pair, err := s.dbPair(r, a.PanelUser)
	if err != nil {
		return err
	}
	if err := s.record(r, "db.delete", name, ispError(s.ISP.Do(r.Context(), "db.delete", a.PanelUser, url.Values{"elid": {pair}}))); err != nil {
		return err
	}
	httpx.NoContent(w)
	return nil
}

func (s *Server) dbPassword(w http.ResponseWriter, r *http.Request) error {
	a, err := writable(r)
	if err != nil {
		return err
	}
	var in struct {
		User     string `json:"user"`
		Password string `json:"password"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	if msg, ok := strongPassword(in.Password); !ok {
		return httpx.Validation(map[string]string{"password": msg})
	}
	name, pair, err := s.dbPair(r, a.PanelUser)
	if err != nil {
		return err
	}
	users, err := s.ISP.List(r.Context(), "db.users", a.PanelUser, url.Values{"elid": {pair}})
	if err != nil {
		return ispError(err)
	}
	if in.User == "" && len(users) == 1 {
		in.User = users[0]["name"]
	}
	found := false
	for _, u := range users {
		found = found || u["name"] == in.User
	}
	if !found {
		return httpx.Validation(map[string]string{"user": "not a user of this database"})
	}
	v := url.Values{"plid": {pair}, "elid": {in.User}, "password": {in.Password}, "confirm": {in.Password}}
	if err := s.record(r, "db.password", name+" / "+in.User, ispError(s.ISP.Do(r.Context(), "db.users.edit", a.PanelUser, v))); err != nil {
		return err
	}
	httpx.NoContent(w)
	return nil
}

// ------------------------------------------------------------------------ FTP

// FTPUser is an FTP account.
type FTPUser struct {
	Name   string `json:"name"`
	Home   string `json:"home"`
	Active bool   `json:"active"`
}

func (s *Server) ftpList(w http.ResponseWriter, r *http.Request) error {
	a := account(r.Context())
	rows, err := s.ISP.List(r.Context(), "ftp.user", a.PanelUser, nil)
	if err != nil {
		return ispError(err)
	}
	out := make([]FTPUser, 0, len(rows))
	for _, row := range rows {
		out = append(out, FTPUser{Name: row["name"], Home: row["home"], Active: row.On("active")})
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": out})
	return nil
}

func (s *Server) ftpCreate(w http.ResponseWriter, r *http.Request) error {
	a, err := writable(r)
	if err != nil {
		return err
	}
	var in struct {
		Name     string `json:"name"`
		Home     string `json:"home"`
		Password string `json:"password"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	problems := map[string]string{}
	in.Name = strings.ToLower(strings.TrimSpace(in.Name))
	if !ftpNameRE.MatchString(in.Name) {
		problems["name"] = "use 2-32 lower-case letters, digits, '.', '_' or '-'"
	}
	if msg, ok := strongPassword(in.Password); !ok {
		problems["password"] = msg
	}
	home := "/" + strings.Trim(in.Home, "/")
	if strings.Contains(home, "..") || strings.ContainsAny(home, "\x00\r\n") || len(home) > 1024 {
		problems["home"] = "choose a folder inside your home directory"
	}
	if len(problems) > 0 {
		return httpx.Validation(problems)
	}
	v := url.Values{"name": {in.Name}, "home": {home}, "passwd": {in.Password}, "confirm": {in.Password}}
	if err := s.record(r, "ftp.create", in.Name, ispError(s.ISP.Do(r.Context(), "ftp.user.edit", a.PanelUser, v))); err != nil {
		return err
	}
	httpx.JSON(w, http.StatusCreated, map[string]string{"name": in.Name, "home": home})
	return nil
}

func (s *Server) ftpDelete(w http.ResponseWriter, r *http.Request) error {
	a, err := writable(r)
	if err != nil {
		return err
	}
	name := r.PathValue("name")
	if !ftpNameRE.MatchString(name) {
		return httpx.ErrNotFound
	}
	if err := s.record(r, "ftp.delete", name, ispError(s.ISP.Do(r.Context(), "ftp.user.delete", a.PanelUser, url.Values{"elid": {name}}))); err != nil {
		return err
	}
	httpx.NoContent(w)
	return nil
}

func (s *Server) ftpPassword(w http.ResponseWriter, r *http.Request) error {
	a, err := writable(r)
	if err != nil {
		return err
	}
	var in struct {
		Password string `json:"password"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	name := r.PathValue("name")
	if !ftpNameRE.MatchString(name) {
		return httpx.ErrNotFound
	}
	if msg, ok := strongPassword(in.Password); !ok {
		return httpx.Validation(map[string]string{"password": msg})
	}
	v := url.Values{"elid": {name}, "passwd": {in.Password}, "confirm": {in.Password}}
	if err := s.record(r, "ftp.password", name, ispError(s.ISP.Do(r.Context(), "ftp.user.edit", a.PanelUser, v))); err != nil {
		return err
	}
	httpx.NoContent(w)
	return nil
}

// ----------------------------------------------------------------------- cron

// CronJob is a scheduled command. ID is ISPmanager's key, made URL-safe.
type CronJob struct {
	ID          string `json:"id"`
	Command     string `json:"command"`
	Schedule    string `json:"schedule"`
	Active      bool   `json:"active"`
	Description string `json:"description"`
}

func cronID(key string) string { return base64.RawURLEncoding.EncodeToString([]byte(key)) }

func cronKey(id string) (string, bool) {
	b, err := base64.RawURLEncoding.DecodeString(id)
	if err != nil || len(b) == 0 || len(b) > 4096 {
		return "", false
	}
	return string(b), true
}

func (s *Server) cronJobs(r *http.Request, user string) ([]CronJob, error) {
	rows, err := s.ISP.List(r.Context(), "scheduler", user, nil)
	if err != nil {
		return nil, ispError(err)
	}
	out := make([]CronJob, 0, len(rows))
	for _, row := range rows {
		out = append(out, CronJob{
			ID: cronID(row["key"]), Command: row["command"], Schedule: row["interval"],
			Active: row.On("active"), Description: row["description"],
		})
	}
	return out, nil
}

func (s *Server) cronList(w http.ResponseWriter, r *http.Request) error {
	a := account(r.Context())
	jobs, err := s.cronJobs(r, a.PanelUser)
	if err != nil {
		return err
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": jobs})
	return nil
}

func (s *Server) cronCreate(w http.ResponseWriter, r *http.Request) error {
	a, err := writable(r)
	if err != nil {
		return err
	}
	var in struct {
		Command     string `json:"command"`
		Schedule    string `json:"schedule"` // "*/5 * * * *"
		Description string `json:"description"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	problems := map[string]string{}
	cmd, ok := cronCommand(in.Command)
	if !ok {
		problems["command"] = "enter one command line (up to 1000 characters)"
	}
	fields := strings.Fields(in.Schedule)
	if !cronSchedule(fields) {
		problems["schedule"] = "use five crontab fields, e.g. */5 * * * *"
	}
	if len(in.Description) > 200 || strings.ContainsAny(in.Description, "\r\n") {
		problems["description"] = "keep it to one line"
	}
	if len(problems) > 0 {
		return httpx.Validation(problems)
	}
	v := url.Values{
		"command": {cmd}, "schedule_type": {"type_expert"}, "active": {"on"}, "description": {in.Description},
		"input_min": {fields[0]}, "input_hour": {fields[1]}, "input_dmonth": {fields[2]},
		"input_month": {fields[3]}, "input_dweek": {fields[4]},
	}
	if err := s.record(r, "cron.create", in.Schedule+" "+cmd, ispError(s.ISP.Do(r.Context(), "scheduler.edit", a.PanelUser, v))); err != nil {
		return err
	}
	// ISPmanager does not answer with the new key: find the job it just stored
	created := CronJob{Command: cmd, Schedule: strings.Join(fields, " "), Active: true, Description: in.Description}
	if jobs, err := s.cronJobs(r, a.PanelUser); err == nil {
		for i := len(jobs) - 1; i >= 0; i-- {
			if jobs[i].Command == cmd && strings.Join(strings.Fields(jobs[i].Schedule), " ") == created.Schedule {
				created = jobs[i]
				break
			}
		}
	}
	httpx.JSON(w, http.StatusCreated, created)
	return nil
}

func (s *Server) cronFind(r *http.Request, user string) (*CronJob, string, error) {
	key, ok := cronKey(r.PathValue("id"))
	if !ok {
		return nil, "", httpx.ErrNotFound
	}
	jobs, err := s.cronJobs(r, user)
	if err != nil {
		return nil, "", err
	}
	for i := range jobs {
		if jobs[i].ID == r.PathValue("id") {
			return &jobs[i], key, nil
		}
	}
	return nil, "", httpx.NewError(http.StatusNotFound, "not_found", "Cron job not found.")
}

func (s *Server) cronUpdate(w http.ResponseWriter, r *http.Request) error {
	a, err := writable(r)
	if err != nil {
		return err
	}
	var in struct {
		Active *bool `json:"active"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	if in.Active == nil {
		return httpx.Validation(map[string]string{"active": "is required"})
	}
	job, key, err := s.cronFind(r, a.PanelUser)
	if err != nil {
		return err
	}
	fn, action := "scheduler.suspend", "cron.disable"
	if *in.Active {
		fn, action = "scheduler.resume", "cron.enable"
	}
	if err := s.record(r, action, job.Schedule+" "+job.Command, ispError(s.ISP.Do(r.Context(), fn, a.PanelUser, url.Values{"elid": {key}}))); err != nil {
		return err
	}
	job.Active = *in.Active
	httpx.JSON(w, http.StatusOK, job)
	return nil
}

func (s *Server) cronDelete(w http.ResponseWriter, r *http.Request) error {
	a, err := writable(r)
	if err != nil {
		return err
	}
	job, key, err := s.cronFind(r, a.PanelUser)
	if err != nil {
		return err
	}
	if err := s.record(r, "cron.delete", job.Schedule+" "+job.Command, ispError(s.ISP.Do(r.Context(), "scheduler.delete", a.PanelUser, url.Values{"elid": {key}}))); err != nil {
		return err
	}
	httpx.NoContent(w)
	return nil
}

// ----------------------------------------------------------------------- mail

// MailDomain is a domain that receives mail.
type MailDomain struct {
	Name   string `json:"name"`
	Active bool   `json:"active"`
	DKIM   string `json:"dkim"`
	DMARC  string `json:"dmarc"`
}

// Mailbox is an e-mail account.
type Mailbox struct {
	Address string  `json:"address"`
	Active  bool    `json:"active"`
	UsedMB  float64 `json:"used_mb"`
	QuotaMB float64 `json:"quota_mb"`
	Aliases string  `json:"aliases"`
}

func (s *Server) mailDomainList(w http.ResponseWriter, r *http.Request) error {
	a := account(r.Context())
	rows, err := s.ISP.List(r.Context(), "emaildomain", a.PanelUser, nil)
	if err != nil {
		return ispError(err)
	}
	out := make([]MailDomain, 0, len(rows))
	for _, row := range rows {
		out = append(out, MailDomain{Name: row["name"], Active: row.On("active"), DKIM: row["dkim"], DMARC: row["dmarc"]})
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": out})
	return nil
}

func (s *Server) mailDomainCreate(w http.ResponseWriter, r *http.Request) error {
	a, err := writable(r)
	if err != nil {
		return err
	}
	var in struct {
		Name string `json:"name"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	name, ok := domain(in.Name)
	if !ok {
		return httpx.Validation(map[string]string{"name": "enter a domain such as example.uz"})
	}
	form, err := s.ISP.Call(r.Context(), "emaildomain.edit", a.PanelUser, nil)
	if err != nil {
		return ispError(err)
	}
	v := form.Values()
	v.Set("name", name)
	v.Set("dkim", "on")
	v.Set("dmarc", "on")
	if err := s.record(r, "mail.domain.create", name, ispError(s.ISP.Do(r.Context(), "emaildomain.edit", a.PanelUser, v))); err != nil {
		return err
	}
	httpx.JSON(w, http.StatusCreated, map[string]string{"name": name})
	return nil
}

func (s *Server) mailDomainDelete(w http.ResponseWriter, r *http.Request) error {
	a, err := writable(r)
	if err != nil {
		return err
	}
	name, ok := domain(r.PathValue("domain"))
	if !ok {
		return httpx.ErrNotFound
	}
	if err := s.record(r, "mail.domain.delete", name, ispError(s.ISP.Do(r.Context(), "emaildomain.delete", a.PanelUser, url.Values{"elid": {name}}))); err != nil {
		return err
	}
	httpx.NoContent(w)
	return nil
}

func (s *Server) mailboxList(w http.ResponseWriter, r *http.Request) error {
	a := account(r.Context())
	rows, err := s.ISP.List(r.Context(), "email", a.PanelUser, nil)
	if err != nil {
		return ispError(err)
	}
	out := make([]Mailbox, 0, len(rows))
	for _, row := range rows {
		aliases := row["aliases"]
		if aliases == "-" {
			aliases = ""
		}
		out = append(out, Mailbox{
			Address: row["name"], Active: row.On("active"),
			UsedMB: row.Float("size_used"), QuotaMB: row.Float("size_total"), Aliases: aliases,
		})
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": out})
	return nil
}

func address(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	local, dom, ok := strings.Cut(s, "@")
	if !ok || !localRE.MatchString(local) || strings.Contains(local, "..") {
		return "", false
	}
	d, ok := domain(dom)
	if !ok {
		return "", false
	}
	return local + "@" + d, true
}

func (s *Server) mailboxCreate(w http.ResponseWriter, r *http.Request) error {
	a, err := writable(r)
	if err != nil {
		return err
	}
	var in struct {
		Address  string `json:"address"`
		Password string `json:"password"`
		QuotaMB  int    `json:"quota_mb"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	problems := map[string]string{}
	addr, ok := address(in.Address)
	if !ok {
		problems["address"] = "enter an address such as info@example.uz"
	}
	if msg, ok := strongPassword(in.Password); !ok {
		problems["password"] = msg
	}
	if in.QuotaMB < 0 || in.QuotaMB > 1<<20 {
		problems["quota_mb"] = "is out of range"
	}
	if len(problems) > 0 {
		return httpx.Validation(problems)
	}
	local, dom, _ := strings.Cut(addr, "@")
	v := url.Values{"name": {local}, "domainname": {dom}, "passwd": {in.Password}, "confirm": {in.Password}}
	if in.QuotaMB > 0 {
		v.Set("maxsize", strconv.Itoa(in.QuotaMB))
	}
	if err := s.record(r, "mail.box.create", addr, ispError(s.ISP.Do(r.Context(), "email.edit", a.PanelUser, v))); err != nil {
		return err
	}
	httpx.JSON(w, http.StatusCreated, map[string]string{"address": addr})
	return nil
}

func (s *Server) mailboxDelete(w http.ResponseWriter, r *http.Request) error {
	a, err := writable(r)
	if err != nil {
		return err
	}
	addr, ok := address(r.PathValue("address"))
	if !ok {
		return httpx.ErrNotFound
	}
	if err := s.record(r, "mail.box.delete", addr, ispError(s.ISP.Do(r.Context(), "email.delete", a.PanelUser, url.Values{"elid": {addr}}))); err != nil {
		return err
	}
	httpx.NoContent(w)
	return nil
}

func (s *Server) mailboxPassword(w http.ResponseWriter, r *http.Request) error {
	a, err := writable(r)
	if err != nil {
		return err
	}
	var in struct {
		Password string `json:"password"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	addr, ok := address(r.PathValue("address"))
	if !ok {
		return httpx.ErrNotFound
	}
	if msg, ok := strongPassword(in.Password); !ok {
		return httpx.Validation(map[string]string{"password": msg})
	}
	v := url.Values{"elid": {addr}, "passwd": {in.Password}, "confirm": {in.Password}}
	if err := s.record(r, "mail.box.password", addr, ispError(s.ISP.Do(r.Context(), "email.edit", a.PanelUser, v))); err != nil {
		return err
	}
	httpx.NoContent(w)
	return nil
}

// ---------------------------------------------------------------------- usage

// Usage is one resource limit of the account.
type Usage struct {
	Key   string  `json:"key"`   // limit_quota, limit_db, ...
	Label string  `json:"label"` // English label from ISPmanager (the app translates by key)
	Unit  string  `json:"unit"`  // mib, unit, ...
	Used  float64 `json:"used"`
	Total float64 `json:"total"` // 0 = unlimited
}

func (s *Server) usageRows(r *http.Request, user string) ([]Usage, error) {
	rows, err := s.ISP.List(r.Context(), "userstat", user, nil)
	if err != nil {
		return nil, ispError(err)
	}
	out := make([]Usage, 0, len(rows))
	for _, row := range rows {
		key := row["name"+ispmgr.OrigSuffix]
		if key == "" {
			continue
		}
		out = append(out, Usage{
			Key: key, Label: strings.TrimSpace(row["name"]), Unit: row["units"+ispmgr.OrigSuffix],
			Used: row.Float("usages_used"), Total: row.Float("usages_total"),
		})
	}
	return out, nil
}

func (s *Server) usage(w http.ResponseWriter, r *http.Request) error {
	a := account(r.Context())
	u, err := s.usageRows(r, a.PanelUser)
	if err != nil {
		return err
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": u})
	return nil
}

// -------------------------------------------------------------------- account

func (s *Server) listAccounts(w http.ResponseWriter, r *http.Request) error {
	p, _ := principal(r)
	list, err := s.Accounts.List(r.Context(), p)
	if err != nil {
		return httpx.ErrUnavailable.WithCause(err)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": list})
	return nil
}

func (s *Server) accountOverview(w http.ResponseWriter, r *http.Request) error {
	a := account(r.Context())
	u, err := s.usageRows(r, a.PanelUser)
	if err != nil {
		// the overview still opens when ISPmanager is slow: usage is optional
		s.Log.Warn("usage unavailable", "error", err)
		u = nil
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"account": a, "usage": u})
	return nil
}
