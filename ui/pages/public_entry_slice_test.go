package pages

import (
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/cfcoimbra/mycfc/internal/validation"
)

func TestPublicRegistrationKeepsConsentAndValidationContracts(t *testing.T) {
	page := RegistrationPage{CSRFField: templ.Raw(""), Name: "Pessoa Exemplo", Email: "pessoa@example.test", DateOfBirth: "1990-01-01", TermsURL: "/legal/termos-gerais/v1", ImageURL: "/legal/uso-imagem/v1", TermsAccepted: true, TurnstileSiteKey: "synthetic-site-key", Errors: validation.FieldErrors{"email": "Reveja o endereço.", "accept_terms": "Reveja os termos."}}
	body := renderAccountSlice(t, registrationContent(page))
	for _, want := range []string{`Dados da conta`, `Termos e privacidade`, `value="Pessoa Exemplo"`, `value="pessoa@example.test"`, `value="1990-01-01"`, `name="registration_token"`, `name="company"`, `tabindex="-1"`, `name="password_confirmation"`, `name="accept_terms"`, `checked`, `href="/legal/termos-gerais/v1"`, `href="/legal/uso-imagem/v1"`, `href="/legal/privacidade"`, `facultativa`, `href="#accept_terms"`, `role="alert"`, `cf-turnstile`, `href="/login"`} {
		if !strings.Contains(body, want) {
			t.Errorf("registration missing %q", want)
		}
	}
	if strings.Count(body, `type="submit"`) != 1 || strings.Contains(body, `value="Reveja os termos."`) {
		t.Error("registration changed primary task or echoed error in a field")
	}
	if strings.Contains(body, `name="password" value=`) || strings.Contains(body, `name="password_confirmation" value=`) {
		t.Error("sensitive inputs repopulated")
	}
	page.TurnstileSiteKey = ""
	page.TermsAccepted = false
	page.Errors = nil
	body = renderAccountSlice(t, registrationContent(page))
	if strings.Contains(body, `cf-turnstile`) || strings.Contains(body, `type="checkbox" required checked`) {
		t.Error("optional check or unchecked consent changed")
	}
}

func TestPublicLandingKeepsAllEntryAndClubDestinations(t *testing.T) {
	body := renderAccountSlice(t, landingContent(LandingPage{HeroURL: "/assets/club.jpg"}))
	for _, want := range []string{`aria-label="Acesso ao MyCFCoimbra"`, `href="/registo"`, `href="/login"`, `href="https://cfcoimbra.com/o-clube/"`, `href="https://cfcoimbra.com/noticias/"`, `href="https://cfcoimbra.com/eventos/"`, `href="https://cfcoimbra.com/contactos/"`, `href="mailto:`, `href="tel:`} {
		if !strings.Contains(body, want) {
			t.Errorf("landing missing %q", want)
		}
	}
	if strings.Count(body, `class="landing-primary"`) != 1 {
		t.Error("landing has no single primary account entry")
	}
}

func TestPublicLegalRetainsSuppliedDocumentAndVersion(t *testing.T) {
	body := renderAccountSlice(t, legalContent(LegalPage{Title: "Termos gerais", Version: "v1", SHA256: "synthetic-digest", Content: templ.Raw("<h1>Termos gerais</h1><p>Texto de teste.</p>")}))
	for _, want := range []string{`aria-label="Termos gerais"`, `<h1>Termos gerais</h1>`, `Texto de teste.`, `Versão: v1`, `synthetic-digest`} {
		if !strings.Contains(body, want) {
			t.Errorf("legal missing %q", want)
		}
	}
	if strings.Count(body, `<h1>`) != 1 {
		t.Error("legal added a second document heading")
	}
}
