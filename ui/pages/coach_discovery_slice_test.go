package pages

import (
 "strings"
 "testing"
)

func TestCoachGroupDiscoveryKeepsOnePrimaryAndScopedSecondaryTasks(t *testing.T) {
 p := TrainingGroupsPage{Mode: "list", CanCreate: true, CreateURL: "/groups/create", Groups: []TrainingGroupRow{{Name: "Cadetes", URL: "/groups/g", ScopeName: "Competição", MemberCount: 2, HasWeek: true}}}
 body := renderTrainingGroups(t, p)
 for _, want := range []string{"Cadetes", "2 atletas", "Semana disponível", `href="/groups/g"`, "Criar grupo"} { if !strings.Contains(body,want) {t.Errorf("list missing %q",want)} }
 if strings.Contains(body,"Abrir grupo") {t.Error("duplicate group action")}
 p.Mode = "detail";p.Group=p.Groups[0];p.PlannerURL="/planner?group_id=g";p.AddURL="/groups/g/atletas";p.RenameURL="/groups/g/nome";p.CollectionURL="/groups"
 body=renderTrainingGroups(t,p)
 for _, want := range []string{"Abrir semana", "Mais tarefas deste grupo", `href="/groups/g/atletas"`, `href="/groups/g/nome"`, "Atletas do grupo"} { if !strings.Contains(body,want) {t.Errorf("detail missing %q",want)} }
 if strings.Count(body,`action--primary`) != 1 {t.Error("detail should have one primary action")}
 p.Group.MemberCount=0;p.Group.HasWeek=false
 body=renderTrainingGroups(t,p)
 if !strings.Contains(body,"Ainda sem atletas") || !strings.Contains(body,"Criar semana") || strings.Count(body,`action--primary`)!=1 {t.Error("empty roster loses separate draft-week path or primary add action")}
}

func TestCoachPlannerGroupDiscoveryDoesNotInventAudienceOnReadError(t *testing.T) {
 p:=StructuredTrainingPage{Management:true,SelectedGroupID:"g",PlannerAudiences:[]StructuredTrainingAudience{{GroupID:"g",GroupName:"Cadetes",Scope:"Competição",MemberCount:2}}}
 body:=renderScheduleComponent(t,structuredPlannerContext(p))
 for _, want:=range []string{"Cadetes", "Competição", "2 atletas", `href="/admin/treinos/estruturados/grupos/g"`, `name="group_id"`} {if !strings.Contains(body,want) {t.Errorf("planner missing %q",want)}}
 p.SelectedGroupID="unknown";body=renderScheduleComponent(t,structuredPlannerContext(p))
 if strings.Contains(body,`grupos/unknown`) {t.Error("unscoped group link")}
 p.PlannerAudiences=nil;p.Error="Falha de leitura";body=renderScheduleComponent(t,structuredPlannerContext(p))
 if strings.Contains(body,"Ainda sem grupos para selecionar") {t.Error("read error rendered as empty")}
 p.Error="";body=renderScheduleComponent(t,structuredPlannerContext(p))
 if !strings.Contains(body,"Ainda sem grupos para selecionar") || !strings.Contains(body,"Consultar grupos de treino") {t.Error("no-group discovery missing")}
}

func TestCoachPublicationConsequenceVisibleOnlyAfterValidReview(t *testing.T) {
 p:=publicationReviewFixture()
 body:=renderPublicationReview(t,p)
 if !strings.Contains(body,"Antes de confirmar") || !strings.Contains(body,"Cada atleta recebe apenas as suas instruções") || strings.Index(body,"Destinatários desta revisão")>strings.Index(body,"Antes de confirmar") || strings.Index(body,"Antes de confirmar")>strings.Index(body,"Publicar revisão") {t.Error("consequence and audience must precede confirmation")}
 p.NoChanges=true;body=renderPublicationReview(t,p)
 if !strings.Contains(body,"não cria outra publicação") {t.Error("no-op consequence missing")}
 p.Mode="error";p.Error="A semana mudou";body=renderPublicationReview(t,p)
 if strings.Contains(body,"Antes de confirmar") || strings.Contains(body,"Cada atleta recebe apenas as suas instruções") {t.Error("stale audience/consequence shown as fresh")}
}
