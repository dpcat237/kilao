# Remote state (task 18) — DOCUMENTED, inert by default so the credential-free static gate
# runs `terraform init -backend=false`. Uncomment + fill the bucket/table (yours to supply) for a
# real run; never commit state (see .gitignore). conventions §Cross-stack: remote/gitignored state.
#
# terraform {
#   backend "s3" {
#     bucket         = "kilao-tfstate-<your-account>"   # pre-created, versioned, encrypted
#     key            = "eks/terraform.tfstate"
#     region         = "eu-west-1"
#     dynamodb_table = "kilao-tflock"                    # pre-created lock table
#     encrypt        = true
#   }
# }
