package changes

import (
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/account"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/apiclient"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/events"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/page"
	"github.com/Scrollout/scrollout-f2-shared/assert"
)

// formView is the form for one domain, with the values that the person entered.
type formView struct {
	Action  string
	IsNew   bool
	Domain  string
	NextHop apiclient.NextHop
	// SpamLevel is the text that the browser sent. It can be no number.
	SpamLevel string
	// ETag is the version of the domain that the person has seen.
	ETag string

	DomainFault    *fault
	NextHopFault   *fault
	SpamLevelFault *fault
	Summary        *summary
	// Current has the values in use, if another person changed them in the meantime.
	Current *apiclient.DomainValues
	// LastFailed is the address of the last change, if it failed.
	LastFailed string
	// Change is only on the page of a change.
	Change *changeView
}

// summary is above the form, and gets the focus.
type summary struct {
	Text   page.TextKey
	Fields []fieldFault
}

type fieldFault struct {
	Label page.TextKey
	// Target is the ID of the control.
	Target string
	Fault  *fault
}

// fault says what is wrong and what to do.
type fault struct {
	Key page.TextKey
	// Detail is the text of the API, for a code that is newer than this program.
	Detail string
	// Address is the domain that has the entered name already.
	Address string
}

func newDomainForm(domain string, values apiclient.DomainValues) formView {
	return formView{
		Action: "/domains/new", IsNew: true, Domain: domain, NextHop: values.NextHop, SpamLevel: values.SpamLevel.String(),
	}
}

func existingDomainForm(found apiclient.Domain) formView {
	return formView{
		Action: domainAddress(found.Domain), Domain: found.Domain, ETag: found.ETag,
		NextHop: found.NextHop, SpamLevel: found.SpamLevel.String(),
	}
}

// NewForm shows an empty form for a new domain.
func (p *Pages) NewForm(v page.Visit) {
	// A new form shows this level ("Valid values" of the specification).
	const standardLevel = 5
	p.showForm(v, http.StatusOK, newDomainForm("", apiclient.DomainValues{SpamLevel: standardLevel}))
}

// ChangeForm shows the values in use, with a note if the last change failed (FR-049).
func (p *Pages) ChangeForm(v page.Visit) {
	found, err := p.api.GetDomain(v.R.Context(), v.Token, v.R.PathValue("domain"))
	if err != nil {
		p.fail(v, err)
		return
	}
	last, err := p.api.LastChange(v.R.Context(), v.Token, found.Domain)
	if err != nil {
		p.fail(v, err)
		return
	}
	form := existingDomainForm(found)
	form.noteFailed(last)
	p.showForm(v, http.StatusOK, form)
}

// noteFailed adds the note about the last change of the domain, if it failed. A new domain has no settings in use, so no note.
func (f *formView) noteFailed(last apiclient.Change) {
	if f.IsNew {
		return
	}
	if last.Result == apiclient.Failed {
		f.LastFailed = changeAddress(last.Domain, last.Revision)
	}
}

func (p *Pages) showForm(v page.Visit, status int, form formView) {
	content := page.View{Account: v.Account.Name, HasError: form.Summary != nil, Body: form}
	switch {
	case form.Change != nil:
		content.Title, content.Subject = page.TextKey("change.title"), form.Domain
	case form.IsNew:
		content.Title = page.TextKey("form.titleNew")
	default:
		content.Title, content.Subject = page.TextKey("field.domain"), form.Domain
	}
	p.pages.Show(v.W, v.R, status, "form", content)
}

// Add stores a new domain.
func (p *Pages) Add(v page.Visit) {
	form, valid := p.readForm(v)
	if !valid {
		return
	}
	change, err := p.api.AddDomain(v.R.Context(), v.Token, form.Domain, form.values())
	p.afterSave(v, form, change, err)
}

// Change stores new values of a domain. The address names the domain, and the form cannot change it.
func (p *Pages) Change(v page.Visit) {
	form, valid := p.readForm(v)
	if !valid {
		return
	}
	change, err := p.api.ChangeDomain(v.R.Context(), v.Token, form.Domain, form.ETag, form.values())
	p.afterSave(v, form, change, err)
}

// KeepForm answers a save if the settings API gives no role. It shows only values that the person entered.
func (p *Pages) KeepForm(v page.Visit, err error) {
	if form, valid := p.readForm(v); valid {
		form.noteFailed(p.lastChange(v, form, err))
		p.notSaved(v, form, err)
	}
}

// readForm answers itself if the form is not readable. It checks no value, because the API does this (FR-017).
func (p *Pages) readForm(v page.Visit) (formView, bool) {
	// The values need less than 1 KB.
	const maxForm = 16 << 10
	v.R.Body = http.MaxBytesReader(v.W, v.R.Body, maxForm)
	if err := v.R.ParseForm(); err != nil {
		if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
			p.pages.ShowMessage(v.W, v.R, http.StatusRequestEntityTooLarge, v.Account.Name, page.TextKey("tooLarge.title"), page.TextKey("tooLarge.text"))
		} else {
			p.pages.ShowMessage(v.W, v.R, http.StatusBadRequest, v.Account.Name, page.TextKey("badRequest.title"), page.TextKey("badRequest.text"))
		}
		return formView{}, false
	}
	form := formView{
		NextHop: apiclient.NextHop(v.R.PostFormValue("nextHop")), SpamLevel: v.R.PostFormValue("spamLevel"), ETag: v.R.PostFormValue("etag"),
	}
	if form.Domain = v.R.PathValue("domain"); form.Domain != "" {
		form.Action = domainAddress(form.Domain)
	} else {
		form.Action, form.IsNew, form.Domain = "/domains/new", true, v.R.PostFormValue("domain")
	}
	return form, true
}

// values are for the API. A level that is no number becomes 0, and the API rejects it.
func (f *formView) values() apiclient.DomainValues {
	level, err := strconv.Atoi(f.SpamLevel)
	if err != nil {
		level = 0
	}
	return apiclient.DomainValues{NextHop: f.NextHop, SpamLevel: apiclient.SpamLevel(level)}
}

// toChange shows the page of a stored change. A reload of this page does not save again.
func toChange(v page.Visit, change apiclient.Change) {
	page.Redirect(v.W, v.R, changeAddress(change.Domain, change.Revision))
}

// afterSave goes to the page of the change, or shows the form again with all entered values (FR-013).
func (p *Pages) afterSave(v page.Visit, form formView, change apiclient.Change, err error) {
	if err == nil {
		// The settings API gets the call from the admin UI, so only this log line has the address of the person. The revision
		// joins both. A second save that stores nothing gets no line.
		events.LogEvent(v.R, p.logger, slog.LevelInfo, events.EventChangeStored,
			slog.String("revision", change.Revision.String()), slog.String("account", v.Account.Subject))
		toChange(v, change)
		return
	}
	last := p.lastChange(v, form, err)
	form.noteFailed(last)
	kind := apiclient.TypeOf(err)
	if (kind == apiclient.TypeDomainChanged || kind == apiclient.TypeDomainExists) && form.isStoredBy(v.Account, last) {
		toChange(v, last)
		return
	}
	switch kind {
	case apiclient.TypeInvalidValues:
		form.addFaults(err)
		p.showForm(v, http.StatusUnprocessableEntity, form)
	case apiclient.TypeDomainExists:
		form.DomainFault = &fault{Key: page.TextKey("fault.domainExists"), Address: domainAddress(form.Domain)}
		form.Summary = &summary{Text: page.TextKey("error.values"), Fields: []fieldFault{
			{Label: page.TextKey("field.domain"), Target: "domain", Fault: form.DomainFault},
		}}
		p.showForm(v, http.StatusConflict, form)
	case apiclient.TypeDomainChanged:
		p.showConflict(v, form, last)
	case apiclient.TypeUnauthenticated, apiclient.TypeRoleMissing, apiclient.TypeNotFound:
		p.notSaved(v, form, err)
	default:
		p.noAnswerToSave(v, form, err)
	}
}

// lastChange is for the answer to a save that failed. It is empty for a new domain, unless this name exists already. It is also
// empty without an answer, because the entered values are more important than a note about this change.
func (p *Pages) lastChange(v page.Visit, form formView, failure error) apiclient.Change {
	if form.IsNew && apiclient.TypeOf(failure) != apiclient.TypeDomainExists {
		return apiclient.Change{}
	}
	last, err := p.api.LastChange(v.R.Context(), v.Token, form.Domain)
	if err != nil {
		p.logger.WarnContext(v.R.Context(), "the last change is not known", slog.Any("error", err))
		return apiclient.Change{}
	}
	return last
}

// isStoredBy says if the same person made this change with the entered values, e.g. with the first click of a double click.
func (f *formView) isStoredBy(person account.Account, last apiclient.Change) bool {
	// A change without an author has empty names too, so an empty account would match it.
	assert.Require(assert.Text("Subject", person.Subject))
	entered := f.values()
	return last.Actor == apiclient.Actor{Issuer: person.Issuer, Subject: person.Subject} &&
		last.NewValues.SpamLevel == entered.SpamLevel && storedForm(last.NewValues.NextHop) == storedForm(entered.NextHop)
}

// storedForm writes a next hop as the settings API stores it, but always with its port. It checks nothing:
// the API rejects a text that is no next hop.
func storedForm(nextHop apiclient.NextHop) apiclient.NextHop {
	host, port, err := net.SplitHostPort(string(nextHop))
	if err != nil {
		// A name without a port, or an IPv6 address, whose brackets are optional.
		host, port = strings.Trim(string(nextHop), "[]"), "25"
	}
	if strings.ContainsAny(host, "[]") {
		return nextHop
	}
	host = strings.ToLower(strings.TrimRight(host, "."))
	if address, err := netip.ParseAddr(host); err == nil {
		host = address.Unmap().String()
	}
	return apiclient.NextHop(net.JoinHostPort(host, strings.TrimLeft(port, "0")))
}

// conflictText names the cause of the other version. A version is the number of a change (contract of the settings API). If the
// form shows a change that failed later, its values went back, and no other person changed them.
func (f *formView) conflictText(last apiclient.Change) page.TextKey {
	if last.Result == apiclient.Failed && f.ETag == `"`+last.Revision.String()+`"` {
		return page.TextKey("error.domainChangedBack")
	}
	return page.TextKey("error.domainChanged")
}

// showConflict shows the values in use next to the entered ones. The next save is based on the version in use (FR-022).
func (p *Pages) showConflict(v page.Visit, form formView, last apiclient.Change) {
	text := form.conflictText(last)
	current, err := p.api.GetDomain(v.R.Context(), v.Token, form.Domain)
	if err != nil {
		// The form keeps the old version, so the next save finds the conflict again.
		p.notSaved(v, form, err)
		return
	}
	form.ETag, form.Current = current.ETag, &current.DomainValues
	form.Summary = &summary{Text: text}
	p.showForm(v, http.StatusConflict, form)
}

func (p *Pages) notSaved(v page.Visit, form formView, err error) {
	switch apiclient.TypeOf(err) {
	case apiclient.TypeUnauthenticated, apiclient.TypeRoleMissing,
		// afterSave answers them, and the question for the values in use never gets one.
		apiclient.TypeInvalidValues, apiclient.TypeDomainChanged, apiclient.TypeDomainExists:
		p.fail(v, err)
	case apiclient.TypeNotFound:
		// Nobody can remove a domain. So the person changed a domain that waited, and its addition has failed.
		again := newDomainForm(form.Domain, form.values())
		again.SpamLevel = form.SpamLevel
		again.Summary = &summary{Text: page.TextKey("form.additionFailed")}
		p.showForm(v, http.StatusConflict, again)
	default:
		p.noAnswerToSave(v, form, err)
	}
}

// noAnswerToSave is for no answer, and for a type of a later version of the API. The form keeps all entered values.
func (p *Pages) noAnswerToSave(v page.Visit, form formView, err error) {
	p.logger.WarnContext(v.R.Context(), "a change was not saved", slog.Any("error", err))
	form.Summary = &summary{Text: page.TextKey("error.notSaved")}
	p.showForm(v, http.StatusServiceUnavailable, form)
}

// addFaults puts each message next to its field and into the summary.
func (f *formView) addFaults(err error) {
	f.Summary = &summary{Text: page.TextKey("error.values")}
	problem, _ := errors.AsType[*apiclient.Problem](err)
	// faultTexts has a text for each code of the settings API.
	faultTexts := map[string]page.TextKey{
		"required":             page.TextKey("fault.required"),
		"not-a-domain-name":    page.TextKey("fault.notADomainName"),
		"not-a-next-hop":       page.TextKey("fault.notANextHop"),
		"port-out-of-range":    page.TextKey("fault.portOutOfRange"),
		"is-the-gateway":       page.TextKey("fault.isTheGateway"),
		"not-an-offered-level": page.TextKey("fault.notAnOfferedLevel"),
	}
	for _, wrong := range problem.Errors {
		found := &fault{Key: faultTexts[wrong.Code], Detail: wrong.Detail}
		field := fieldFault{Fault: found}
		switch wrong.Field {
		case "domain":
			field.Label, field.Target, f.DomainFault = page.TextKey("field.domain"), "domain", found
		case "nextHop":
			field.Label, field.Target, f.NextHopFault = page.TextKey("field.nextHop"), "next-hop", found
		default:
			field.Label, field.Target, f.SpamLevelFault = page.TextKey("field.spamLevel"), "spam-level-1", found
		}
		f.Summary.Fields = append(f.Summary.Fields, field)
	}
}
