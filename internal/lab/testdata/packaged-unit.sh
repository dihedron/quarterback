u=$(printf '[Service]\nExecStart=/bin/sleep 9999\n[Install]\nWantedBy=multi-user.target\n')
mkdir -p /usr/lib/systemd/system
if [ ! -f /usr/lib/systemd/system/packaged.service ]; then
	echo "$u" >/usr/lib/systemd/system/packaged.service
	systemctl enable packaged && systemctl daemon-reload && systemctl start packaged
	echo "$u" >/etc/systemd/system/packaged.service
fi
