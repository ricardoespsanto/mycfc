package pages

import (
	"bytes"
	"context"
	"github.com/a-h/templ"
	"github.com/cfcoimbra/mycfc/internal/validation"
	"strings"
	"testing"
)

func renderAccountSlice(t *testing.T, component templ.Component) string {
	t.Helper()
	var out bytes.Buffer
	if err := component.Render(context.Background(), &out); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestAccountEntryLoginKeepsIdentityErrorAndSecondaryLinks(t *testing.T) {
	p := LoginPage{CSRFField: templ.Raw(""), Email: "person@example.test", Next: "/today", Error: "Não foi possível iniciar sessão."}
	body := renderAccountSlice(t, loginContent(p))
	for _, want := range []string{`name="identifier"`, `value="person@example.test"`, `name="password"`, `type="password"`, `name="next" value="/today"`, `aria-invalid="true"`, `href="#identifier"`, `role="alert"`, `aria-label="Outras opções de acesso"`, `href="/recuperar-palavra-passe"`, `href="/registo"`} {
		if !strings.Contains(body, want) {
			t.Errorf("login missing %q", want)
		}
	}
	if strings.Count(body, `type="submit"`) != 1 || strings.Contains(body, "<br") {
		t.Error("login lost one primary form action or kept inline link break")
	}
	p.Error = ""
	body = renderAccountSlice(t, loginContent(p))
	if strings.Contains(body, `aria-invalid="true"`) {
		t.Error("valid login flagged invalid")
	}
}

func TestAccountRecoveryPreservesGenericConfirmationAndResetValidation(t *testing.T) {
	request := renderAccountSlice(t, passwordRecoveryRequestContent(PasswordRecoveryRequestPage{CSRFField: templ.Raw("")}))
	for _, want := range []string{`name="identifier"`, `type="text"`, `href="/login"`, `aria-label="Outras opções de acesso"`, `identificadores CFC de menores`} {
		if !strings.Contains(request, want) {
			t.Errorf("request missing %q", want)
		}
	}
	confirmation := renderAccountSlice(t, passwordRecoveryConfirmationContent())
	for _, want := range []string{"Consulte o seu email", "Se os dados corresponderem", "e o envio for possível", "poderá receber", "60 minutos", "tutor ou da administração"} {
		if !strings.Contains(confirmation, want) {
			t.Errorf("confirmation missing %q", want)
		}
	}
	if strings.Contains(confirmation, "Email enviado") || strings.Contains(confirmation, "Foi enviado") {
		t.Error("generic confirmation claims delivery")
	}
	reset := renderAccountSlice(t, passwordRecoveryResetContent(PasswordRecoveryResetPage{CSRFField: templ.Raw(""), Errors: validation.FieldErrors{"password": "Reveja a palavra-passe."}}))
	for _, want := range []string{`name="token"`, `name="password"`, `name="password_confirmation"`, `aria-invalid="true"`, `href="#password"`, `role="alert"`, `type="submit"`} {
		if !strings.Contains(reset, want) {
			t.Errorf("reset missing %q", want)
		}
	}
	if strings.Contains(reset, `value="Reveja a palavra-passe."`) {
		t.Error("reset echo in sensitive input")
	}
	invalid := renderAccountSlice(t, passwordRecoveryInvalidContent())
	if !strings.Contains(invalid, "Pedir um novo link") || !strings.Contains(invalid, "já foi utilizado") || !strings.Contains(invalid, `href="/login"`) {
		t.Error("invalid-link recovery lost")
	}
}

func TestAccountEmailVerificationStatesKeepDistinctConsequences(t *testing.T) {
	for _, state := range []struct {
		success      bool
		want, absent string
	}{{true, "Email confirmado", "Não foi possível confirmar"}, {false, "Não foi possível confirmar o email", "O endereço de email foi confirmado"}} {
		body := renderAccountSlice(t, emailVerificationContent(EmailVerificationPage{Success: state.success}))
		if !strings.Contains(body, state.want) || strings.Contains(body, state.absent) || strings.Count(body, `href="/login"`) != 1 || strings.Count(body, `action--primary`) != 1 {
			t.Errorf("verification success=%t wrong state", state.success)
		}
	}
}
