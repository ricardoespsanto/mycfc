package pages

import (
 "bytes"
 "context"
 "strings"
 "testing"
 "github.com/a-h/templ"
)

func renderMemberCollection(t *testing.T, page MembersPage) string {
 t.Helper()
 page.Form.CSRFField=templ.Raw("")
 var out bytes.Buffer
 if err:=membersContent(page).Render(context.Background(),&out);err!=nil {t.Fatal(err)}
 return out.String()
}

func TestAdminMemberCollectionKeepsOneScopedDetailAndReturn(t *testing.T) {
 p:=MembersPage{ReturnURL:"/admin/membros?page=2&q=Ana",Search:"Ana",PreviousURL:"/admin/membros?page=1&q=Ana",NextURL:"/admin/membros?page=3&q=Ana",Members:[]MemberListItem{{ID:"person-a",Name:"Ana",Email:"ana@example.test",Dependent:true,Active:true},{ID:"person-b",Name:"Berta",LoginID:"CFC-8",Active:false}}}
 body:=renderMemberCollection(t,p)
 for _,want:=range []string{`2 nesta página`,`value="Ana"`,`Limpar pesquisa`,`Menor a cargo`,`Desativada`,`CFC-8`,`page%3D2%26q%3DAna%23member-person-a`,`Paginação de membros`} {if !strings.Contains(body,want){t.Errorf("missing %q",want)}}
 if strings.Count(body,`href="/admin/membros/person-a?`)!=1 || strings.Count(body,`href="/admin/membros/person-b?`)!=1 {t.Error("duplicate member row links")}
 if strings.Count(body,`data-task-open="criar-conta"`)!=1 {t.Error("collection primary task entry missing or duplicated")}
 p.Members=nil;body=renderMemberCollection(t,p)
 if !strings.Contains(body,"Sem resultados nesta pesquisa") || strings.Contains(body,"Ainda sem membros no diretório") {t.Error("filtered empty claimed entire directory absent")}
 p.Search="";body=renderMemberCollection(t,p)
 if !strings.Contains(body,"Sem membros nesta página") {t.Error("empty later page claimed entire directory absent")}
 p.PreviousURL="";body=renderMemberCollection(t,p)
 if !strings.Contains(body,"Ainda sem membros no diretório") {t.Error("first-page empty state absent")}
}

func TestAdminSeasonCollectionKeepsCurrentAndSelectionExplicit(t *testing.T) {
 p:=SeasonsPage{Mode:"list",HasCurrent:true,CreateURL:"/admin/epocas/criar",ReturnURL:"/admin/membros",Rows:[]SeasonRow{{ID:"s1",Name:"Época atual",Code:"A",StartsOn:"2026-09-01",EndsOn:"2027-08-31",Current:true,SelectURL:"/admin/epocas/s1/selecionar"},{ID:"s2",Name:"Época futura",Code:"B",StartsOn:"2027-09-01",EndsOn:"2028-08-31",SelectURL:"/admin/epocas/s2/selecionar"}}}
 body:=renderSeasons(t,p)
 for _,want:=range []string{"Época atual","Atual","Época futura","2027-09-01 a 2028-08-31","pré-visualização e confirmação",`href="/admin/epocas/s2/selecionar"`} {if !strings.Contains(body,want){t.Errorf("missing %q",want)}}
 if strings.Count(body,`href="/admin/epocas/s2/selecionar"`)!=1 || strings.Count(body,`action--primary`)!=1 {t.Error("duplicate season selection/primary action")}
 p.Rows=nil;p.PreviousURL="/admin/epocas";body=renderSeasons(t,p)
 if !strings.Contains(body,"Sem épocas nesta página") || strings.Contains(body,"Ainda sem épocas") {t.Error("later-page empty overstated")}
 p.Error="Falha na leitura";p.HasCurrent=false;body=renderSeasons(t,p)
 if strings.Contains(body,"Sem época atual") || strings.Contains(body,"Sem épocas nesta página") || strings.Contains(body,"Ainda sem épocas") {t.Error("read error rendered as empty/current fact")}
}
