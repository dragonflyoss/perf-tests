FROM grafana/k6:2.3.0

ENV K6_NO_USAGE_REPORT=true

COPY tools/proxy-bench/proxy-bench.js tools/proxy-bench/summary.js /home/k6/

ENTRYPOINT ["k6", "run", "/home/k6/proxy-bench.js"]
