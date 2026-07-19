#!/bin/bash
./bin/cos --audit ./audit/chain.log &
npm run dev &
source ./sandbox/L1-python/venv/bin/activate
python ./sandbox/L1-python/manifest.json &
tail -f audit/chain.log
