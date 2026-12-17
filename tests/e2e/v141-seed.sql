-- Données de la recette 1.4.1 (tests/e2e/v141.mjs) : une machine Debian 13 aux paquets anciens, une Windows.
-- Adapter le schéma : psql … -c "SET search_path=<schéma de test>" -f tests/e2e/v141-seed.sql
SET search_path=regie141;
INSERT INTO machines(id, hostname, os, os_name, os_version, arch, agent_version, ip, online) VALUES
 ('11111111-1111-1111-1111-111111111111','lxc-test-deb13','linux','Debian GNU/Linux 13 (trixie)','13','amd64','1.4.1','192.168.1.240',true),
 ('22222222-2222-2222-2222-222222222222','pc-test-win11','windows','Windows 11 Pro','10.0.26100','amd64','1.4.0','192.168.1.241',false);
INSERT INTO inventory(machine_id, data) VALUES
 ('11111111-1111-1111-1111-111111111111', '{"hostname":"lxc-test-deb13","domain":"home.lan","os":{"family":"linux","name":"Debian GNU/Linux 13 (trixie)","version":"13","arch":"amd64","boot_time":1797000000},
  "hardware":{"manufacturer":"QEMU","model":"Standard PC (Q35 + ICH9, 2009)","cpu_model":"Intel(R) N100","cpu_cores":2,"cpu_threads":2,"memory_bytes":2147483648,"is_virtual":true},
  "disks":[{"mount":"/","total_bytes":8000000000,"free_bytes":1000000000,"used_pct":87.5}],
  "network":[{"name":"eth0","mac":"bc:24:11:aa:bb:cc","ips":["192.168.1.240","fe80::be24:11ff:feaa:bbcc%eth0","2a02:a03f:1234:5600:be24:11ff:feaa:bbcc"]}],
  "software":[
   {"name":"openssh-server","version":"1:9.7p1-6","source":"dpkg","source_name":"openssh","source_version":"1:9.7p1-6"},
   {"name":"openssh-client","version":"1:9.7p1-6","source":"dpkg","source_name":"openssh","source_version":"1:9.7p1-6"},
   {"name":"libssl3t64","version":"3.2.1-3","source":"dpkg","source_name":"openssl","source_version":"3.2.1-3"},
   {"name":"bash","version":"5.2.21-2","source":"dpkg"}]}'),
 ('22222222-2222-2222-2222-222222222222', '{"hostname":"pc-test-win11","os":{"family":"windows","name":"Windows 11 Pro","version":"10.0.26100"},"hardware":{"manufacturer":"LENOVO","model":"ThinkPad","cpu_model":"Intel Core i5","memory_bytes":17179869184},"disks":[],"network":[],"software":[{"name":"7-Zip","version":"23.01","source":"registry"}]}');
