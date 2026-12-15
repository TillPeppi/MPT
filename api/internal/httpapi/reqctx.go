package httpapi

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
)

// Die Strict-Handler aus apigen bekommen nur den Context, nicht den Request.
// reqInfo transportiert darum Client-IP, die Sitzungs-Cookies und zu setzende Cookies.

type ctxKey int

const reqInfoKey ctxKey = 1

const (
	memberCookie = "mpt_member"
	adminCookie  = "mpt_admin"
)

type reqInfo struct {
	ip          string
	memberToken string
	adminToken  string

	mu         sync.Mutex
	setCookies []*http.Cookie
}

func infoFrom(ctx context.Context) *reqInfo {
	if ri, ok := ctx.Value(reqInfoKey).(*reqInfo); ok {
		return ri
	}
	return &reqInfo{}
}

// clientIP aus dem Context (nach RealIP, falls TRUST_PROXY).
func clientIP(ctx context.Context) string { return infoFrom(ctx).ip }

func (ri *reqInfo) addCookie(c *http.Cookie) {
	ri.mu.Lock()
	defer ri.mu.Unlock()
	ri.setCookies = append(ri.setCookies, c)
}

// withRequestInfo legt reqInfo in den Context und schreibt gesammelte Cookies vor dem ersten Byte der Antwort.
func (s *Server) withRequestInfo(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ri := &reqInfo{ip: s.realClientIP(r)}
		if c, err := r.Cookie(memberCookie); err == nil {
			ri.memberToken = c.Value
		}
		if c, err := r.Cookie(adminCookie); err == nil {
			ri.adminToken = c.Value
		}
		cw := &cookieWriter{ResponseWriter: w, ri: ri}
		next.ServeHTTP(cw, r.WithContext(context.WithValue(r.Context(), reqInfoKey, ri)))
	})
}

// realClientIP: Absender-IP. Nur wenn der direkte Absender ein vertrauter Proxy ist (TRUST_PROXY/TRUSTED_PROXIES),
// zählt X-Forwarded-For – und zwar von rechts der erste Eintrag, der kein vertrauter Proxy ist (die linken Einträge
// kann der Client selbst setzen). X-Real-IP / True-Client-IP werden bewusst ignoriert.
func (s *Server) realClientIP(r *http.Request) string {
	remote := hostOnly(r.RemoteAddr)
	if !s.cfg.TrustProxy || !s.trusted(remote) {
		return remote
	}
	var hops []string
	for _, h := range r.Header.Values("X-Forwarded-For") {
		for _, p := range strings.Split(h, ",") {
			if p = strings.TrimSpace(p); p != "" {
				hops = append(hops, p)
			}
		}
	}
	for i := len(hops) - 1; i >= 0; i-- {
		a, err := netip.ParseAddr(hostOnly(hops[i]))
		if err != nil {
			return remote // kaputter Header: dem direkten Absender zuordnen
		}
		if !s.trusted(a.String()) {
			return a.Unmap().String()
		}
	}
	return remote
}

func (s *Server) trusted(ip string) bool {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return false
	}
	a = a.Unmap()
	for _, p := range s.cfg.TrustedProxies {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

func hostOnly(addr string) string {
	if h, _, err := net.SplitHostPort(addr); err == nil {
		return h
	}
	return strings.TrimSpace(addr)
}

type cookieWriter struct {
	http.ResponseWriter
	ri      *reqInfo
	flushed bool
}

func (c *cookieWriter) flushCookies() {
	if c.flushed {
		return
	}
	c.flushed = true
	c.ri.mu.Lock()
	defer c.ri.mu.Unlock()
	for _, ck := range c.ri.setCookies {
		http.SetCookie(c.ResponseWriter, ck)
	}
}

func (c *cookieWriter) WriteHeader(code int) {
	c.flushCookies()
	c.ResponseWriter.WriteHeader(code)
}

func (c *cookieWriter) Write(b []byte) (int, error) {
	c.flushCookies()
	return c.ResponseWriter.Write(b)
}

func (c *cookieWriter) Unwrap() http.ResponseWriter { return c.ResponseWriter }

// sessionCookie baut ein Sitzungs-Cookie. maxAge < 0 löscht es.
func (s *Server) sessionCookie(name, value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   s.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	}
}
