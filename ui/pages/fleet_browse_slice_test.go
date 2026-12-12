package pages

import (
 "bytes"
 "context"
 "strings"
 "testing"
 "github.com/a-h/templ"
)

func renderFleetSlice(t *testing.T, p FleetPage) string {
 t.Helper()
 p.Meta.CSRFField=templ.Raw("")
 p.EquipmentForm.CSRFField=templ.Raw("")
 p.MaintenanceForm.CSRFField=templ.Raw("")
 p.RepairForm.CSRFField=templ.Raw("")
 var b bytes.Buffer
 if err:=fleetContent(p).Render(context.Background(),&b);err!=nil {t.Fatal(err)}
 return b.String()
}
func renderFleetMemberSlice(t *testing.T,p FleetReportPage) string {
 t.Helper()
 p.RepairForm.CSRFField=templ.Raw("")
 var b bytes.Buffer
 if err:=fleetReportContent(p).Render(context.Background(),&b);err!=nil {t.Fatal(err)}
 return b.String()
}

func TestFleetCollectionScopedCountsAndNativeActions(t *testing.T) {
 p:=FleetPage{ReturnURL:"/admin/fleet?repairs_page=2#repair-requests",Counts:[]FleetStatusCount{{Status:"Operational",Total:23}},Repairs:[]FleetRepair{{ID:"r",Equipment:"Barco 1",Description:"Quilha partida",Status:"Pendente",ReportedAt:"12/11/2026"}},Maintenance:[]FleetMaintenance{{ID:"m",Equipment:"Barco 2",Description:"Inspecionar",Status:"Scheduled",ScheduledFor:"12/12/2026 09:00"}},Equipment:[]FleetEquipment{{ID:"e",AssetTag:"B-1",Name:"Barco",Type:"Boat",Status:"Operational"}}}
 body:=renderFleetSlice(t,p)
 for _,want:=range []string{"23","Operacional","1 nesta página","Reportada em 12/11/2026","Agendada para 12/12/2026 09:00","Quilha partida","Iniciar análise","Concluir manutenção","Retirar da frota","Editar","Reportar avaria"} {if !strings.Contains(body,want){t.Errorf("missing %q",want)}}
 if strings.Contains(body,"1 pendentes") || strings.Contains(body,"1 agendadas") {t.Error("page count claimed overall inventory")}
 p.Repairs=nil;p.Maintenance=nil;p.Equipment=nil;p.RepairsPreviousURL="/admin/fleet#repair-requests";p.MaintenancePreviousURL="/admin/fleet#maintenance-schedule";p.EquipmentPreviousURL="/admin/fleet#equipment-inventory"
 body=renderFleetSlice(t,p)
 for _,want:=range []string{"Sem reparações nesta página","Sem manutenções nesta página","Sem equipamentos nesta página"} {if !strings.Contains(body,want){t.Errorf("missing %q",want)}}
 if strings.Contains(body,"Sem reparações pendentes") || strings.Contains(body,"Ainda sem equipamentos") {t.Error("later page rendered as global absence")}
}
func TestFleetMemberReportDistinctFromAdminAndBoundedResults(t *testing.T) {
 p:=FleetReportPage{OpenRepairs:[]FleetRepairSummary{{ID:"r",EquipmentID:"e",Equipment:"B-1 - Barco",Description:"Quilha partida",Status:"Pendente",ReportedAt:"12/11/2026",ReportedByUser:true}}}
 body:=renderFleetMemberSlice(t,p)
 for _,want:=range []string{"Reportar avaria","1 nesta lista","Reportada por si","Quilha partida","Pendente"} {if !strings.Contains(body,want){t.Errorf("missing %q",want)}}
 for _,bad:=range []string{"/admin/fleet/equipment/","/admin/repairs/status","Agendar manutenção","Retirar da frota"} {if strings.Contains(body,bad){t.Errorf("member sees admin operation %q",bad)}}
 p.OpenRepairs=nil;body=renderFleetMemberSlice(t,p)
 if !strings.Contains(body,"Sem avarias abertas") || !strings.Contains(body,"Sem resoluções nesta lista") {t.Error("bounded member list empty state missing")}
}
func TestFleetEquipmentDetailKeepsIdentityAndHistory(t *testing.T) {
 p:=EquipmentEditPage{Form:EquipmentForm{ID:"e",AssetTag:"B-1",Name:"Barco",Type:"Boat",Status:"Operational",ExpectedUpdatedAt:"version"},ReturnURL:"/admin/fleet?equipment_page=2#equipment-e",Audit:[]EquipmentAuditItem{{Action:"Atualização",Actor:"Admin",OccurredAt:"12/11/2026"}}}
 p.Form.CSRFField=templ.Raw("")
 var b bytes.Buffer
 if err:=equipmentEditContent(p).Render(context.Background(),&b);err!=nil {t.Fatal(err)}
 body:=b.String()
 for _,want:=range []string{"B-1 · Barco","Editar equipamento e consultar o histórico","Dados do equipamento","Histórico do equipamento","Atualização","equipment_page=2#equipment-e","expected_updated_at"} {if !strings.Contains(body,want){t.Errorf("missing %q",want)}}
}
