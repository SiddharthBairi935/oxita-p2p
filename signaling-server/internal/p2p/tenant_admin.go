package p2p

import (
 "encoding/json"
 "net/http"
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
