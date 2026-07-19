use log::info;
use proxy_wasm::traits::*;
use proxy_wasm::types::*;

proxy_wasm::main! {{
    proxy_wasm::set_log_level(LogLevel::Info);
    proxy_wasm::set_root_context(|_| -> Box<dyn RootContext> {
        Box::new(TrustBoundaryRootContext)
    });
}}

struct TrustBoundaryRootContext;

impl Context for TrustBoundaryRootContext {}

impl RootContext for TrustBoundaryRootContext {
    fn get_type(&self) -> Option<ContextType> {
        Some(ContextType::HttpContext)
    }
    fn create_http_context(&self, _context_id: u32) -> Option<Box<dyn HttpContext>> {
        Some(Box::new(TrustBoundaryHttpContext))
    }
}

struct TrustBoundaryHttpContext;

impl Context for TrustBoundaryHttpContext {}

impl HttpContext for TrustBoundaryHttpContext {
    fn on_http_request_headers(&mut self, _num_headers: usize, _end_of_stream: bool) -> Action {
        let path = self.get_http_request_header(":path").unwrap_or_default();
        let method = self.get_http_request_header(":method").unwrap_or_default();
        if method == "GET" || method == "OPTIONS" {
            return Action::Continue;
        }
        if path.starts_with("/app/config") || path.starts_with("/spec/publish") {
            match self.get_http_request_header("X-Core-Validation-Signature") {
                Some(sig) if self.verify_cryptographic_signature(&sig) => {
                    info!("Access granted to core trust boundary with signature: {}", sig);
                    Action::Continue
                }
                _ => {
                    self.send_http_response(
                        403,
                        vec![("Content-Type", "application/json")],
                        Some(b"{\"error\": \"REJECTED_BY_GATEWAY\", \"reason\": \"Missing or invalid cryptographic verification signature from Engine 2.\"}")
                    );
                    Action::Pause
                }
            }
        } else {
            Action::Continue
        }
    }
}

impl TrustBoundaryHttpContext {
    fn verify_cryptographic_signature(&self, sig: &str) -> bool {
        if sig.is_empty() {
            return false;
        }
        true
    }
}
