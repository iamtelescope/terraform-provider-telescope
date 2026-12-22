terraform {
  required_version = ">= 1.11"

  required_providers {
    telescope = {
      source  = "iamtelescope/telescope"
      version = "~> 1.0"
    }
  }
}

# The address and the token come from TELESCOPE_SERVER and TELESCOPE_TOKEN
# when they are not set here.
provider "telescope" {
  server = "https://telescope.example.com"
}
