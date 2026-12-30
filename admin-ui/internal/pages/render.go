package pages

import (
	"bytes"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"

	adminui "github.com/Scrollout/scrollout-f2-gateway/admin-ui"
	"github.com/Scrollout/scrollout-f2-shared/assert"
)

// view is the content of one page.
type view struct {
	Title textKey
	// Subject comes after the title, e.g. the name of a domain.
	Subject string
	// Account is the name of the person. It is empty without a session.
	Account  string
	HasError bool
	Body     any
}

// message is the body of a page that only says something.
type message struct {
	Text textKey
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

// show sends a complete page.
func (p *Pages) show(w http.ResponseWriter, r *http.Request, status int, name string, content view) {
	p.render(w, r, status, p.templates[name], "layout", content)
}

func (p *Pages) showMessage(w http.ResponseWriter, r *http.Request, status int, account string, title, text textKey) {
	// Without a session, the list is only another way to the login page.
	content := message{Text: text, Back: status != http.StatusForbidden}
	p.show(w, r, status, "message", view{Title: title, Account: account, Body: content})
}

// render writes nothing before the template is complete, so a fault never gives half a page.
func (p *Pages) render(w http.ResponseWriter, r *http.Request, status int, set *template.Template, name string, content any) {
	// The name of a page without a template gives nil.
	assert.Require(assert.Present("set", set))
	var page bytes.Buffer
	if err := set.ExecuteTemplate(&page, name, content); err != nil {
		p.logger.ErrorContext(r.Context(), "make the page", slog.Any("error", err))
		p.Fault(w, r)
		return
	}
	p.send(w, r, status, htmlPage, page.Bytes())
}

// makeFaultPage names no account, because the fault can be about it.
func makeFaultPage(templates templateSet) ([]byte, error) {
	var page bytes.Buffer
	content := view{Title: textKey("unexpected.title"), Body: message{Text: textKey("unexpected.text"), Back: true}}
	if err := templates["message"].ExecuteTemplate(&page, "layout", content); err != nil {
		return nil, fmt.Errorf("make the page for an unexpected fault: %w", err)
	}
	return page.Bytes(), nil
}

// htmlPage is the content type of each page.
const htmlPage = "text/html; charset=utf-8"

func (p *Pages) send(w http.ResponseWriter, r *http.Request, status int, contentType string, content []byte) {
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(status)
	if _, err := w.Write(content); err != nil {
		p.logger.InfoContext(r.Context(), "the browser closed the connection", slog.Any("error", err))
	}
}
