import subprocess
import re
import os
import json
import urllib.request

API_URL = "http://localhost:8080/v1/chat/completions" # Adjust to your local endpoint layout

def run_build():
    result = subprocess.run(["go", "build", "./..."], capture_output=True, text=True)
    return result.returncode, result.stderr

def parse_errors(stderr):
    # Pattern to match Go compiler output lines
    pattern = r"([^:\n]+):(\d+):(\d+):\s+(.*)"
    return re.findall(pattern, stderr)

def query_local_ai(error_msg, file_context):
    prompt = f"""You are an automated Go compiler repair agent. Fix the following compilation error.
    
ERROR: {error_msg}
FILE CONTEXT:
{file_context}

Provide the correction by returning a valid JSON object matching this schema exactly, with no conversational text or markdown blocks:
{{
    "action": "replace_line" or "delete_line",
    "line_number": int,
    "new_content": "exact string to place if action is replace_line"
}}
"""
    
    req_body = json.dumps({
        "model": "local",
        "messages": [{"role": "user", "content": prompt}],
        "temperature": 0.1
    }).encode('utf-8')
    
    try:
        req = urllib.request.Request(API_URL, data=req_body, headers={'Content-Type': 'application/json'})
        with urllib.request.urlopen(req, timeout=30) as res:
            response = json.loads(res.read().decode('utf-8'))
            # Robust parsing handling OpenAI compatible shape vs raw text
            content = response['choices'][0]['message']['content']
            # Strip markdown code block wrappers if the model hallucinated them
            content = re.sub(r"```json|```", "", content).strip()
            return json.loads(content)
    except Exception as e:
        print(f"[-] AI Query or Parsing Failed: {e}")
        return None

def apply_fix(filename, patch):
    if not patch: return False
    
    with open(filename, 'r') as f:
        lines = f.readlines()
        
    line_idx = patch['line_number'] - 1
    action = patch['action']
    
    if action == "delete_line":
        print(f"[+] Deleting line {patch['line_number']} in {filename}")
        lines.pop(line_idx)
    elif action == "replace_line":
        print(f"[+] Replacing line {patch['line_number']} in {filename} with: {patch['new_content']}")
        lines[line_idx] = patch['new_content'] + "\n"
        
    with open(filename, 'w') as f:
        f.writelines(lines)
    return True

def main():
    print("[*] Initiating COS AutoFix Verification Loop...")
    for iteration in range(10): # Guard against infinite execution loops
        returncode, stderr = run_build()
        if returncode == 0:
            print("[+] Go compilation successful! No further errors detected.")
            break
            
        errors = parse_errors(stderr)
        if not errors:
            print(f"[-] Unparseable build failures encountered:\n{stderr}")
            break
            
        # Target the first compilation blocker explicitly
        filename, line_str, col_str, error_msg = errors[0]
        line_num = int(line_str)
        print(f"[*] Found error in {filename} at line {line_num}: {error_msg}")
        
        if not os.path.exists(filename):
            print(f"[-] File path {filename} could not be resolved.")
            break
            
        with open(filename, 'r') as f:
            all_lines = f.readlines()
            # Feed the model a window of context around the error line
            start = max(0, line_num - 5)
            end = min(len(all_lines), line_num + 5)
            file_context = "".join([f"{idx+1}: {line}" for idx, line in enumerate(all_lines[start:end])])
            
        patch = query_local_ai(error_msg, file_context)
        if patch:
            apply_fix(filename, patch)
        else:
            print("[-] Unable to obtain a reliable structured patch from the AI engine.")
            break
            
if __name__ == "__main__":
    main()
