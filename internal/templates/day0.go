package templates

// Şablon başına day-0 iskeletleri (text/template; day0.RenderData alanları).
// Hiçbiri gerçek imajla doğrulanmadı; ayrıntı için docs/vm-imajlari.md.
// Arayüz adları konuk işletim sisteminde farklı olduğundan iskeletler yalnızca
// {{.Hostname}} ve {{.MgmtIP}} kullanır.

const skelJunos = `/* NetLab day-0 (Junos) */
system {
    host-name {{.Hostname}};
    services {
        ssh {
            root-login allow;
        }
        netconf {
            ssh;
        }
    }
}
interfaces {
    fxp0 {
        unit 0 {
            family inet {
                dhcp;
            }
        }
    }
}
`

const skelASAv = `! NetLab day-0 (ASAv)
hostname {{.Hostname}}
interface Management0/0
 management-only
 nameif management
 security-level 100
 ip address dhcp setroute
 no shutdown
!
http server enable
http 0.0.0.0 0.0.0.0 management
ssh 0.0.0.0 0.0.0.0 management
`

const skelFTDv = `{
  "EULA": "accept",
  "Hostname": "{{.Hostname}}",
  "AdminPassword": "DEGISTIR-Admin123",
  "FirewallMode": "routed",
  "IPv4Mode": "dhcp",
  "ManageLocally": "Yes"
}
`

const skelIOSXE = `! NetLab day-0 (IOS XE)
hostname {{.Hostname}}
!
ip domain name lab.local
ip ssh version 2
!
! Örnek: yönetim erişimi için kullanıcı (parolayı değiştirin)
!username admin privilege 15 secret DEGISTIR
!line vty 0 4
! login local
! transport input ssh
end
`

const skelIOSXR = `!! NetLab day-0 (IOS XR)
hostname {{.Hostname}}
ssh server v2
!
!! Örnek: ilk kullanıcı (açmak için ! işaretlerini kaldırın)
!username admin
! group root-lr
! group cisco-support
! secret DEGISTIR
!
`

const skelIOSv = `! NetLab day-0 (IOS)
hostname {{.Hostname}}
!
ip domain-name lab.local
!
interface GigabitEthernet0/0
 ip address dhcp
 no shutdown
!
end
`

const skelNoCloud = `#cloud-config
hostname: {{.Hostname}}
manage_etc_hosts: true
# Örnek: kullanıcı ve paket
#users:
#  - name: lab
#    sudo: ALL=(ALL) NOPASSWD:ALL
#    lock_passwd: false
#    plain_text_passwd: DEGISTIR
#packages:
#  - curl
`

const skelFortiGate = `config system global
    set hostname {{.Hostname}}
end
config system interface
    edit port1
        set mode dhcp
        set allowaccess ping https ssh
    next
end
`

const skelPANOS = `type=dhcp-client
hostname={{.Hostname}}
dns-primary=8.8.8.8
`
