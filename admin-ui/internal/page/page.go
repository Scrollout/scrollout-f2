// Package page makes the HTML pages for the browser: templates, texts, messages and errors.
package page

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"

	adminui "github.com/Scrollout/scrollout-f2-gateway/admin-ui"
	"github.com/Scrollout/scrollout-f2-shared/assert"
	"github.com/Scrollout/scrollout-f2-shared/platform"
)

// View is the content of one page.
type View struct {
	Title TextKey
	// Subject comes after the title, e.g. the name of a domain.
	Subject string
	// Account is the name of the person. It is empty without a session.
	Account  string
	HasError bool
	Body     any
}

// message is the body of a page that only says something.
type message struct {
	Text TextKey
	// Back shows a link to the list.
	Back bool
}

// templateSet has one complete template for each page.
type templateSet map[string]*template.Template

func loadTemplates(known texts) (templateSet, error) {
	shared, err := template.New("").Funcs(template.FuncMap{"t": known.text}).
		ParseFS(adminui.Files, "templates/layout.html", "templates/result.html", "templates/session.html")
	if err != nil {
		return nil, fmt.Errorf("read the templates: %w", err)
	}
	set := templateSet{"result": shared}
	for _, name := range []string{"login", "forward", "message", "list", "form"} {
		page, err := shared.Clone()
		if err != nil {
			return nil, fmt.Errorf("copy the shared templates: %w", err)
		}
		if set[name], err = page.ParseFS(adminui.Files, "templates/"+name+".html"); err != nil {
			return nil, fmt.Errorf("read the templates: %w", err)
		}
	}
	return set, nil
}

// Set has the templates and the texts of all pages.
type Set struct {
	logger    *slog.Logger
	templates templateSet
	texts     texts
	faultPage []byte
}

// New reads all templates and texts, so a fault in them stops the start.
func New(logger *slog.Logger) (*Set, error) {
	if err := assert.Present("logger", logger); err != nil {
		return nil, err
	}
	known, err := loadTexts()
	if err != nil {
		return nil, err
	}
	templates, err := loadTemplates(known)
	if err != nil {
		return nil, err
	}
	faultPage, err := makeFaultPage(templates)
	if err != nil {
		return nil, err
	}
	return &Set{logger: logger, templates: templates, texts: known, faultPage: faultPage}, nil
}

// Show sends a complete page.
func (s *Set) Show(w http.ResponseWriter, r *http.Request, status int, name string, content View) {
	s.render(w, r, status, s.templates[name], "layout", content)
}

// ShowMessage sends a page that only says something.
func (s *Set) ShowMessage(w http.ResponseWriter, r *http.Request, status int, account string, title, text TextKey) {
	// Without a session, the list is only another way to the login page.
	content := message{Text: text, Back: status != http.StatusForbidden}
	s.Show(w, r, status, "message", View{Title: title, Account: account, Body: content})
}

// ShowPart sends only one part of a page, for the script of the page.
func (s *Set) ShowPart(w http.ResponseWriter, r *http.Request, name, part string, content any) {
	s.render(w, r, http.StatusOK, s.templates[name], part, content)
}

// render writes nothing before the template is complete, so a fault never gives half a page.
func (s *Set) render(w http.ResponseWriter, r *http.Request, status int, set *template.Template, name string, content any) {
	assert.Require(assert.Parameter("name", set != nil, "use the name of a page"))
	var page bytes.Buffer
	if err := set.ExecuteTemplate(&page, name, content); err != nil {
		s.logger.ErrorContext(r.Context(), "make the page", slog.Any("error", err))
		s.Fault(w, r)
		return
	}
	s.send(w, r, status, htmlPage, page.Bytes())
}

// makeFaultPage names no account, because the fault can be about it.
func makeFaultPage(templates templateSet) ([]byte, error) {
	var page bytes.Buffer
	content := View{Title: TextKey("unexpected.title"), Body: message{Text: TextKey("unexpected.text"), Back: true}}
	if err := templates["message"].ExecuteTemplate(&page, "layout", content); err != nil {
		return nil, fmt.Errorf("make the page for an unexpected fault: %w", err)
	}
	return page.Bytes(), nil
}

// htmlPage is the content type of each page.
const htmlPage = "text/html; charset=utf-8"

func (s *Set) send(w http.ResponseWriter, r *http.Request, status int, contentType string, content []byte) {
	assert.Require(assert.Parameter("status", http.StatusText(status) != "", "use a status code of net/http"))
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(status)
	if _, err := w.Write(content); err != nil {
		s.logger.InfoContext(r.Context(), "the browser closed the connection", slog.Any("error", err))
	}
}

// SendProblem answers a script in the format of RFC 9457. The type about:blank says that the status code has the complete meaning.
func (s *Set) SendProblem(w http.ResponseWriter, r *http.Request, status int, detail TextKey) {
	text, err := s.texts.text(detail)
	assert.Require(assert.Parameter("detail", err == nil, "use the key of a text"))
	trace, _ := platform.TraceFrom(r.Context())
	content, err := json.Marshal(struct {
		Type     string `json:"type"`
		Title    string `json:"title"`
		Status   int    `json:"status"`
		Detail   string `json:"detail"`
		Instance string `json:"instance"`
	}{"about:blank", http.StatusText(status), status, text, "urn:trace:" + trace.TraceID()})
	assert.Require(err)
	s.send(w, r, status, "application/problem+json", content)
}

// Fault answers after an unexpected fault. Its page is complete since the start of the program: a template or the database can be
// the cause of the fault.
func (s *Set) Fault(w http.ResponseWriter, r *http.Request) {
	s.send(w, r, http.StatusInternalServerError, htmlPage, s.faultPage)
}

// Redirect sends the browser to another page.
func Redirect(w http.ResponseWriter, r *http.Request, target string) {
	assert.Require(assert.Text("target", target))
	http.Redirect(w, r, target, http.StatusSeeOther)
}
