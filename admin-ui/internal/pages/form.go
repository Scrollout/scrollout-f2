package pages

import (
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/apiclient"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/events"
	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/store"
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
	Text   textKey
	Fields []fieldFault
}

type fieldFault struct {
	Label textKey
	// Target is the ID of the control.
	Target string
	Fault  *fault
}

// fault says what is wrong and what to do.
type fault struct {
	Key textKey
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

func (p *Pages) newForm(v visit) {
	// A new form shows this level ("Valid values" of the specification).
	const standardLevel = 5
	p.showForm(v, http.StatusOK, newDomainForm("", apiclient.DomainValues{SpamLevel: standardLevel}))
}

// changeForm shows the values in use, with a note if the last change failed (FR-049).
func (p *Pages) changeForm(v visit) {
	found, err := p.api.GetDomain(v.r.Context(), v.token, v.r.PathValue("domain"))
	if err != nil {
		p.fail(v, err)
		return
	}
	last, err := p.api.LastChange(v.r.Context(), v.token, found.Domain)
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

func (p *Pages) showForm(v visit, status int, form formView) {
	content := view{Account: v.account.Name, HasError: form.Summary != nil, Body: form}
	switch {
	case form.Change != nil:
		content.Title, content.Subject = textKey("change.title"), form.Domain
	case form.IsNew:
		content.Title = textKey("form.titleNew")
	default:
		content.Title, content.Subject = textKey("field.domain"), form.Domain
	}
	p.show(v.w, v.r, status, "form", content)
}

// add stores a new domain.
func (p *Pages) add(v visit) {
	form, valid := p.readForm(v)
	if !valid {
		return
	}
	change, err := p.api.AddDomain(v.r.Context(), v.token, form.Domain, form.values())
	p.afterSave(v, form, change, err)
}

// change stores new values of a domain. The address names the domain, and the form cannot change it.
func (p *Pages) change(v visit) {
	form, valid := p.readForm(v)
	if !valid {
		return
	}
	change, err := p.api.ChangeDomain(v.r.Context(), v.token, form.Domain, form.ETag, form.values())
	p.afterSave(v, form, change, err)
}

// keepForm answers a save if the settings API gives no role. It shows only values that the person entered.
func (p *Pages) keepForm(v visit, err error) {
	if form, valid := p.readForm(v); valid {
		form.noteFailed(p.lastChange(v, form, err))
		p.notSaved(v, form, err)
	}
}

// readForm answers itself if the form is not readable. It checks no value, because the API does this (FR-017).
func (p *Pages) readForm(v visit) (formView, bool) {
	// The values need less than 1 KB.
	const maxForm = 16 << 10
	v.r.Body = http.MaxBytesReader(v.w, v.r.Body, maxForm)
	if err := v.r.ParseForm(); err != nil {
		if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
			p.showMessage(v.w, v.r, http.StatusRequestEntityTooLarge, v.account.Name, textKey("tooLarge.title"), textKey("tooLarge.text"))
		} else {
			p.showMessage(v.w, v.r, http.StatusBadRequest, v.account.Name, textKey("badRequest.title"), textKey("badRequest.text"))
		}
		return formView{}, false
	}
	form := formView{
		NextHop: apiclient.NextHop(v.r.PostFormValue("nextHop")), SpamLevel: v.r.PostFormValue("spamLevel"), ETag: v.r.PostFormValue("etag"),
	}
	if form.Domain = v.r.PathValue("domain"); form.Domain != "" {
		form.Action = domainAddress(form.Domain)
	} else {
		form.Action, form.IsNew, form.Domain = "/domains/new", true, v.r.PostFormValue("domain")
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
func toChange(v visit, change apiclient.Change) {
	redirect(v.w, v.r, changeAddress(change.Domain, change.Revision))
}

// afterSave goes to the page of the change, or shows the form again with all entered values (FR-013).
func (p *Pages) afterSave(v visit, form formView, change apiclient.Change, err error) {
	if err == nil {
		// The settings API gets the call from the admin UI, so only this log line has the address of the person. The revision
		// joins both. A second save that stores nothing gets no line.
		events.LogEvent(v.r, p.logger, slog.LevelInfo, events.EventChangeStored,
			slog.String("revision", change.Revision.String()), slog.String("account", v.account.Subject))
		toChange(v, change)
		return
	}
	last := p.lastChange(v, form, err)
	form.noteFailed(last)
	kind := problemType(err)
	if (kind == apiclient.TypeDomainChanged || kind == apiclient.TypeDomainExists) && form.isStoredBy(v.account, last) {
		toChange(v, last)
		return
	}
	switch kind {
	case apiclient.TypeInvalidValues:
		form.addFaults(err)
		p.showForm(v, http.StatusUnprocessableEntity, form)
	case apiclient.TypeDomainExists:
		form.DomainFault = &fault{Key: textKey("fault.domainExists"), Address: domainAddress(form.Domain)}
		form.Summary = &summary{Text: textKey("error.values"), Fields: []fieldFault{
			{Label: textKey("field.domain"), Target: "domain", Fault: form.DomainFault},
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
func (p *Pages) lastChange(v visit, form formView, failure error) apiclient.Change {
	if form.IsNew && problemType(failure) != apiclient.TypeDomainExists {
		return apiclient.Change{}
	}
	last, err := p.api.LastChange(v.r.Context(), v.token, form.Domain)
	if err != nil {
		p.logger.WarnContext(v.r.Context(), "the last change is not known", slog.Any("error", err))
		return apiclient.Change{}
	}
	return last
}

// isStoredBy says if the same person made this change with the entered values, e.g. with the first click of a double click.
func (f *formView) isStoredBy(account store.Account, last apiclient.Change) bool {
	// A change without an author has empty names too, so an empty account would match it.
	assert.Require(assert.Text("Subject", account.Subject))
	entered := f.values()
	return last.Actor == apiclient.Actor{Issuer: account.Issuer, Subject: account.Subject} &&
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
func (f *formView) conflictText(last apiclient.Change) textKey {
	if last.Result == apiclient.Failed && f.ETag == `"`+last.Revision.String()+`"` {
		return textKey("error.domainChangedBack")
	}
	return textKey("error.domainChanged")
}

// showConflict shows the values in use next to the entered ones. The next save is based on the version in use (FR-022).
func (p *Pages) showConflict(v visit, form formView, last apiclient.Change) {
	text := form.conflictText(last)
	current, err := p.api.GetDomain(v.r.Context(), v.token, form.Domain)
	if err != nil {
		// The form keeps the old version, so the next save finds the conflict again.
		p.notSaved(v, form, err)
		return
	}
	form.ETag, form.Current = current.ETag, &current.DomainValues
	form.Summary = &summary{Text: text}
	p.showForm(v, http.StatusConflict, form)
}

func (p *Pages) notSaved(v visit, form formView, err error) {
	switch problemType(err) {
	case apiclient.TypeUnauthenticated, apiclient.TypeRoleMissing,
		// afterSave answers them, and the question for the values in use never gets one.
		apiclient.TypeInvalidValues, apiclient.TypeDomainChanged, apiclient.TypeDomainExists:
		p.fail(v, err)
	case apiclient.TypeNotFound:
		// Nobody can remove a domain. So the person changed a domain that waited, and its addition has failed.
		again := newDomainForm(form.Domain, form.values())
		again.SpamLevel = form.SpamLevel
		again.Summary = &summary{Text: textKey("form.additionFailed")}
		p.showForm(v, http.StatusConflict, again)
	default:
		p.noAnswerToSave(v, form, err)
	}
}

// noAnswerToSave is for no answer, and for a type of a later version of the API. The form keeps all entered values.
func (p *Pages) noAnswerToSave(v visit, form formView, err error) {
	p.logger.WarnContext(v.r.Context(), "a change was not saved", slog.Any("error", err))
	form.Summary = &summary{Text: textKey("error.notSaved")}
	p.showForm(v, http.StatusServiceUnavailable, form)
}

// addFaults puts each message next to its field and into the summary.
func (f *formView) addFaults(err error) {
	f.Summary = &summary{Text: textKey("error.values")}
	problem, _ := errors.AsType[*apiclient.Problem](err)
	// faultTexts has a text for each code of the settings API.
	faultTexts := map[string]textKey{
		"required":             textKey("fault.required"),
		"not-a-domain-name":    textKey("fault.notADomainName"),
		"not-a-next-hop":       textKey("fault.notANextHop"),
		"port-out-of-range":    textKey("fault.portOutOfRange"),
		"is-the-gateway":       textKey("fault.isTheGateway"),
		"not-an-offered-level": textKey("fault.notAnOfferedLevel"),
	}
	for _, wrong := range problem.Errors {
		found := &fault{Key: faultTexts[wrong.Code], Detail: wrong.Detail}
		field := fieldFault{Fault: found}
		switch wrong.Field {
		case "domain":
			field.Label, field.Target, f.DomainFault = textKey("field.domain"), "domain", found
		case "nextHop":
			field.Label, field.Target, f.NextHopFault = textKey("field.nextHop"), "next-hop", found
		default:
			field.Label, field.Target, f.SpamLevelFault = textKey("field.spamLevel"), "spam-level-1", found
		}
		f.Summary.Fields = append(f.Summary.Fields, field)
	}
}
