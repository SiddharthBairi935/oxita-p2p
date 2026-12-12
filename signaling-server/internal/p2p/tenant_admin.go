package p2p

import (
 "encoding/json"
 "net/http"
 "strconv"
 "strings"
)

type tenantQuotaRequest struct {
 DeviceLimit int `json:"device_limit"`
 SessionLimit int `json:"session_limit"`
}
func(s *Server) authorizeTenantAdmin(r *http.Request) bool {
 return s.enrollmentKey!="" && secureEqual(bearer(r.Header.Get("Authorization")),s.enrollmentKey)
}
func(s *Server) setTenantQuota(w http.ResponseWriter,r *http.Request) {
 if !s.authorizeTenantAdmin(r) { writeJSON(w,http.StatusUnauthorized,map[string]string{"error":"unauthorized"});return }
 if s.store==nil { writeJSON(w,http.StatusServiceUnavailable,map[string]string{"error":"database_unavailable"});return }
 tenantID:=strings.TrimSpace(r.PathValue("tenantID")); if tenantID=="" { writeJSON(w,http.StatusBadRequest,map[string]string{"error":"tenant_id_required"});return }
 r.Body=http.MaxBytesReader(w,r.Body,4096)
 var req tenantQuotaRequest
 if err:=json.NewDecoder(r.Body).Decode(&req);err!=nil { writeJSON(w,http.StatusBadRequest,map[string]string{"error":"invalid_json"});return }
 if req.DeviceLimit<1 || req.DeviceLimit>1000000 || req.SessionLimit<1 || req.SessionLimit>1000000 { writeJSON(w,http.StatusBadRequest,map[string]string{"error":"quota_limits_must_be_between_1_and_1000000"});return }
 if err:=s.store.SetTenantQuota(r.Context(),tenantID,req.DeviceLimit,req.SessionLimit);err!=nil { writeJSON(w,http.StatusServiceUnavailable,map[string]string{"error":"quota_persistence_failed"});return }
 writeJSON(w,http.StatusOK,map[string]any{"tenant_id":tenantID,"device_limit":req.DeviceLimit,"session_limit":req.SessionLimit})
}
func(s *Server) getTenantUsage(w http.ResponseWriter,r *http.Request) {
 if !s.authorizeTenantAdmin(r) { writeJSON(w,http.StatusUnauthorized,map[string]string{"error":"unauthorized"});return }
 if s.store==nil { writeJSON(w,http.StatusServiceUnavailable,map[string]string{"error":"database_unavailable"});return }
 tenantID:=strings.TrimSpace(r.PathValue("tenantID")); if tenantID=="" { writeJSON(w,http.StatusBadRequest,map[string]string{"error":"tenant_id_required"});return }
 usage,err:=s.store.TenantUsage(r.Context(),tenantID,s.tenantMaxDevices,s.tenantMaxSessions)
 if err!=nil { writeJSON(w,http.StatusServiceUnavailable,map[string]string{"error":"usage_query_failed"});return }
 writeJSON(w,http.StatusOK,usage)
}

func(s *Server) exportAuditEvents(w http.ResponseWriter,r *http.Request) {
 if !s.authorizeTenantAdmin(r) { writeJSON(w,http.StatusUnauthorized,map[string]string{"error":"unauthorized"});return }
 if s.store==nil { writeJSON(w,http.StatusServiceUnavailable,map[string]string{"error":"database_unavailable"});return }
 tenantID:=strings.TrimSpace(r.URL.Query().Get("tenant_id"));if tenantID=="" { writeJSON(w,http.StatusBadRequest,map[string]string{"error":"tenant_id_required"});return }
 afterID:=int64(0);if raw:=r.URL.Query().Get("after_id");raw!="" { parsed,err:=strconv.ParseInt(raw,10,64);if err!=nil||parsed<0 { writeJSON(w,http.StatusBadRequest,map[string]string{"error":"invalid_after_id"});return };afterID=parsed }
 limit:=200;if raw:=r.URL.Query().Get("limit");raw!="" { parsed,err:=strconv.Atoi(raw);if err!=nil||parsed<1||parsed>1000 { writeJSON(w,http.StatusBadRequest,map[string]string{"error":"limit_must_be_between_1_and_1000"});return };limit=parsed }
 events,err:=s.store.ListAuditEvents(r.Context(),tenantID,afterID,limit);if err!=nil { writeJSON(w,http.StatusServiceUnavailable,map[string]string{"error":"audit_export_failed"});return }
 writeJSON(w,http.StatusOK,map[string]any{"tenant_id":tenantID,"events":events,"next_after_id":func()int64{if len(events)==0{return afterID};return events[len(events)-1].ID}()})
}

func(s *Server) verifyAuditChain(w http.ResponseWriter,r *http.Request) {
 if !s.authorizeTenantAdmin(r) { writeJSON(w,http.StatusUnauthorized,map[string]string{"error":"unauthorized"});return }
 if s.store==nil { writeJSON(w,http.StatusServiceUnavailable,map[string]string{"error":"database_unavailable"});return }
 tenantID:=strings.TrimSpace(r.URL.Query().Get("tenant_id"));if tenantID=="" { writeJSON(w,http.StatusBadRequest,map[string]string{"error":"tenant_id_required"});return }
 result,err:=s.store.VerifyAuditChain(r.Context(),tenantID);if err!=nil { writeJSON(w,http.StatusServiceUnavailable,map[string]string{"error":"audit_verification_failed"});return }
 status:=http.StatusOK;if !result.Verified { status=http.StatusConflict };writeJSON(w,status,result)
}
