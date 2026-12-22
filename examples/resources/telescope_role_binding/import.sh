# <resource_kind>[:<resource_name>]/<subject_kind>:<subject_name>/<role>
terraform import telescope_role_binding.ops_on_prod connection/prod/group/ops/tlsc-viewer
terraform import telescope_role_binding.auditor global/user/carol/tlsc-auditor
