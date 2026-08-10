#!/bin/bash

curl --fail -H "Authorization: Bearer Oracle" -L0 http://169.254.169.254/opc/v2/instance/metadata/oke_init_script | base64 --decode >/var/run/oke-init.sh
bash /var/run/oke-init.sh

sudo pvresize /dev/sda3
sudo lvextend -l +100%FREE /dev/mapper/ocivolume-root
sudo xfs_growfs /
